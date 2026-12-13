package jpatch

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"slices"
	"sort"
	"unicode/utf8"
)

// MaxDepth 是一份文档里数组和对象最多能嵌套的层数，与 encoding/json 的上限
// 相同：嵌套得更深的文档，标准库的解码器会整个拒绝。
const MaxDepth = 10000

// errDeep 是 scan 在嵌套超出给它的层数时返回的错误。
var errDeep = errors.New("nested too deep")

// text 是一段 check 检查过的 JSON 文本，连同其中每个大容器在哪里结束。
//
// 进入文档的每一段文本——文档本身、每次写入的值——都由 check 检查一遍，而且
// 只检查这一遍：之后读它的代码不再检查任何东西，只量出每个名字和每个值到
// 哪里为止。量一个大的数组或对象时，不再把它从头到尾走一遍，而是到 spans
// 里查。所以打开一个对象的代价只跟它自己的成员有关，跟成员里面还嵌着多少
// 东西无关：一份嵌套了一万层的文档，一层一层打开到底，也只是把它读一遍，
// 而不是一万遍。
type text struct {
	data  []byte
	spans []span // 不小于 minSpan 字节的数组和对象，按开头的位置排列
}

// span 是一个数组或对象在文本里占的那一段，data[start:end]，以及它直接
// 包含多少个成员（或者项）。
type span struct{ start, end, n int }

// minSpan 是要记进 spans 的容器的最小长度。比它小的容器不记，要量的时候
// 现走一遍，最多走这么多字节。
const minSpan = 256

// check 检查 data 恰好是一个 JSON 值——两边可以有空白——并且数组和对象的
// 嵌套不超过 room 层，然后返回这个值，不带两边的空白。
//
// 它与 encoding/json 的 Valid 认定的 JSON 完全相同（FuzzCheck 拿两者互相
// 核对），字符串是不是 UTF-8 也一样不看。
func (in *text) check(room int) (node, error) {
	data := in.data
	start := skipSpace(data, 0)
	end, err := in.scan(start, room)
	if err != nil {
		return node{}, err
	}
	if rest := skipSpace(data, end); rest < len(data) {
		return node{}, unexpected(data, rest)
	}
	// 容器是在闭合时记下的，里面的先于外面的；查的时候要按开头的位置找。
	if len(in.spans) > 1 {
		slices.SortFunc(in.spans, func(a, b span) int { return cmp.Compare(a.start, b.start) })
	}
	return node{in: in, start: start, end: end}, nil
}

// scan 检查从 data[i] 开始的那个值，返回它之后的位置，并把其中的大容器记进
// spans，按它们闭合的先后。它不递归：还没闭合的数组和对象记在 open 里，
// 所以嵌套多深都不占调用栈。
func (t *text) scan(i, room int) (int, error) {
	data := t.data
	var shallow [32]span
	open := shallow[:0] // 还没闭合的容器，由外到内：各自从哪里开始，到现在数到几个成员
	var err error
	for {
		// 这里是一个值的开头。
		if i >= len(data) {
			return 0, unexpected(data, i)
		}
		switch c := data[i]; c {
		case '{', '[':
			if len(open) >= room {
				return 0, errDeep
			}
			open = append(open, span{start: i})
			i = skipSpace(data, i+1)
			if i < len(data) && data[i] == c+2 { // 空的：'}' 是 '{'+2，']' 是 '['+2
				i, open = t.close(i, open)
				break
			}
			open[len(open)-1].n = 1
			if c == '{' {
				if i, err = scanName(data, i); err != nil {
					return 0, err
				}
			}
			continue
		case '"':
			i, err = scanString(data, i)
		case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
			i, err = scanNumber(data, i)
		case 't':
			i, err = scanLiteral(data, i, "true")
		case 'f':
			i, err = scanLiteral(data, i, "false")
		case 'n':
			i, err = scanLiteral(data, i, "null")
		default:
			return 0, unexpected(data, i)
		}
		if err != nil {
			return 0, err
		}
		// 一个值刚结束：它所在的容器要么也结束，要么接着下一个值。
		for {
			if len(open) == 0 {
				return i, nil
			}
			i = skipSpace(data, i)
			if i >= len(data) {
				return 0, unexpected(data, i)
			}
			in := &open[len(open)-1]
			if data[i] == data[in.start]+2 {
				i, open = t.close(i, open)
				continue
			}
			if data[i] != ',' {
				return 0, unexpected(data, i)
			}
			in.n++
			i = skipSpace(data, i+1)
			if data[in.start] == '{' {
				if i, err = scanName(data, i); err != nil {
					return 0, err
				}
			}
			break
		}
	}
}

// close 闭合最里面那个还没闭合的容器，data[i] 是它的 "}" 或 "]"。够大的
// 容器记进 spans。
func (t *text) close(i int, open []span) (int, []span) {
	in := open[len(open)-1]
	if in.end = i + 1; in.end-in.start >= minSpan {
		t.spans = append(t.spans, in)
	}
	return in.end, open[:len(open)-1]
}

// scanName 检查对象成员的名字和它后面的冒号，返回成员的值开始的位置。
func scanName(data []byte, i int) (int, error) {
	if i >= len(data) || data[i] != '"' {
		return 0, unexpected(data, i)
	}
	i, err := scanString(data, i)
	if err != nil {
		return 0, err
	}
	if i = skipSpace(data, i); i >= len(data) || data[i] != ':' {
		return 0, unexpected(data, i)
	}
	return skipSpace(data, i+1), nil
}

// scanString 检查从 data[i] 的引号开始的字符串，返回它之后的位置。
func scanString(data []byte, i int) (int, error) {
	for i++; i < len(data); i++ {
		for plain[data[i]] { // 字符串里绝大多数的字节：一步跳过
			if i++; i == len(data) {
				return 0, unexpected(data, i)
			}
		}
		switch c := data[i]; {
		case c == '"':
			return i + 1, nil
		case c < 0x20:
			return 0, unexpected(data, i)
		case c == '\\':
			if i++; i >= len(data) {
				return 0, unexpected(data, i)
			}
			switch data[i] {
			case '"', '\\', '/', 'b', 'f', 'n', 'r', 't':
			case 'u':
				for n := 0; n < 4; n++ {
					if i++; i >= len(data) || !isHex(data[i]) {
						return 0, unexpected(data, i)
					}
				}
			default:
				return 0, unexpected(data, i)
			}
		}
	}
	return 0, unexpected(data, i)
}

// scanNumber 检查从 data[i] 开始的数字，返回它之后的位置。数字后面跟着
// 什么由调用方看：这里只在数字的文法走不下去的地方停下。
func scanNumber(data []byte, i int) (int, error) {
	if data[i] == '-' {
		i++
	}
	switch {
	case i >= len(data) || !isDigit(data[i]):
		return 0, unexpected(data, i)
	case data[i] == '0':
		i++
	default:
		i = skipDigits(data, i)
	}
	if i < len(data) && data[i] == '.' {
		if i++; i >= len(data) || !isDigit(data[i]) {
			return 0, unexpected(data, i)
		}
		i = skipDigits(data, i)
	}
	if i < len(data) && (data[i] == 'e' || data[i] == 'E') {
		if i++; i < len(data) && (data[i] == '+' || data[i] == '-') {
			i++
		}
		if i >= len(data) || !isDigit(data[i]) {
			return 0, unexpected(data, i)
		}
		i = skipDigits(data, i)
	}
	return i, nil
}

func scanLiteral(data []byte, i int, literal string) (int, error) {
	for n := 0; n < len(literal); n, i = n+1, i+1 {
		if i >= len(data) || data[i] != literal[n] {
			return 0, unexpected(data, i)
		}
	}
	return i, nil
}

func unexpected(data []byte, i int) error {
	if i >= len(data) {
		return errors.New("unexpected end of JSON input")
	}
	return fmt.Errorf("unexpected %q at offset %d", data[i], i)
}

// plain 标出字符串里不需要多看一眼的字节：不是引号，不是反斜杠，也不是
// 控制字符。
var plain = func() (t [256]bool) {
	for c := 0x20; c < 256; c++ {
		t[c] = c != '"' && c != '\\'
	}
	return t
}()

// structural 标出量一个容器到哪里为止时要看的字节：引号和四种括号。
var structural = [256]bool{'"': true, '{': true, '}': true, '[': true, ']': true}

func isSpace(c byte) bool { return c == ' ' || c == '\n' || c == '\t' || c == '\r' }
func isDigit(c byte) bool { return '0' <= c && c <= '9' }
func isHex(c byte) bool   { return isDigit(c) || 'a' <= c|0x20 && c|0x20 <= 'f' }

func skipSpace(data []byte, i int) int {
	for i < len(data) && isSpace(data[i]) {
		i++
	}
	return i
}

func skipDigits(data []byte, i int) int {
	for i < len(data) && isDigit(data[i]) {
		i++
	}
	return i
}

// reader 按顺序读出一个对象的成员。它交出来的 key 就是名字在文本里的那一段，
// 带着引号，不复制；值则是它在文本里的起止位置。
type reader struct {
	in *text
	i  int // 下一个成员之前：在它的名字上、在它前面的逗号上，或者在 "}" 上
}

// read 开始读从 in.data[i] 的 "{" 开始的对象。
func read(in *text, i int) reader { return reader{in, skipSpace(in.data, i+1)} }

// name 读出下一个成员的名字，返回它的值开始的位置；没有下一个成员时 ok 是
// false，这时返回的位置在对象的 "}" 之后。读完名字之后，调用方量出值到哪里
// 为止，再用 after 告诉 reader。
func (r *reader) name() (key []byte, value int, ok bool) {
	raw, i := r.in.data, r.i
	if raw[i] == '}' {
		return nil, i + 1, false
	}
	if raw[i] == ',' {
		i = skipSpace(raw, i+1)
	}
	end := stringEnd(raw, i)
	return raw[i:end], skipSpace(raw, skipSpace(raw, end)+1), true // 越过冒号
}

// after 告诉 reader 刚读的那个成员的值到 end 为止。
func (r *reader) after(end int) { r.i = skipSpace(r.in.data, end) }

// stringEnd 返回从 raw[i] 的引号开始的字符串之后的位置。
func stringEnd(raw []byte, i int) int {
	i++
	// 字符串大多很短：挨个字节看，比调用一次 IndexByte 快。
	for n := 0; n < 32; n++ {
		switch raw[i] {
		case '"':
			return i + 1
		case '\\':
			i++ // 连同它转义的那个字节
		}
		i++
	}
	// 长的字符串：一次找到下一个引号。引号前面紧挨着奇数个反斜杠时，它是
	// 字符串里一个被转义的引号，接着找。
	for ; ; i++ {
		i += bytes.IndexByte(raw[i:], '"')
		n := 0
		for raw[i-1-n] == '\\' {
			n++
		}
		if n%2 == 0 {
			return i + 1
		}
	}
}

// span 返回从 data[i] 开始的那个容器在 spans 里的记录；它不到 minSpan 字节
// 时没有记录，返回 nil。
func (t *text) span(i int) *span {
	n := len(t.spans)
	if n == 0 {
		return nil
	}
	at := sort.Search(n, func(at int) bool { return t.spans[at].start >= i })
	if at == n || t.spans[at].start != i {
		return nil
	}
	return &t.spans[at]
}

// valueEnd 返回从 data[i] 开始的那个值之后的位置。
func (t *text) valueEnd(i int) int {
	raw := t.data
	switch raw[i] {
	case '"':
		return stringEnd(raw, i)
	case '{', '[':
		if s := t.span(i); s != nil {
			return s.end
		}
		// 不在 spans 里，所以它不到 minSpan 字节：走一遍。
		for depth := 0; ; i++ {
			for !structural[raw[i]] {
				i++
			}
			switch raw[i] {
			case '"': // 这里面的字符串都短
				for i++; raw[i] != '"'; i++ {
					if raw[i] == '\\' {
						i++
					}
				}
			case '{', '[':
				depth++
			case '}', ']':
				if depth--; depth == 0 {
					return i + 1
				}
			}
		}
	default: // 数字、true、false、null：到下一个不属于它的字节为止
		for i < len(raw) && raw[i] != ',' && raw[i] != '}' && raw[i] != ']' && !isSpace(raw[i]) {
			i++
		}
		return i
	}
}

// unquote 返回 key 这个 JSON 字符串所写的名字。几乎所有的名字里都没有
// 转义，那时返回的就是 key 引号之间的那段，不复制；有转义时解到 buf 里。
//
// 名字是字节，不强求是 UTF-8：文本里不是 UTF-8 的字节原样留在名字里，一个
// 落单的代理项转义（"\ud83d"）解成这个代理项按 UTF-8 的办法编出来的三个
// 字节，而不是像 encoding/json 那样把读不出来的东西都换成 U+FFFD。这样，
// 两个不同的代理项、两段不同的坏字节，在这里始终是不同的名字，不会因为都
// “读不出来”而被当成同一个成员，丢掉其中一个。（直接把那三个字节写在文本
// 里，写的是同一个名字。）
func unquote(buf, key []byte) []byte {
	s := key[1 : len(key)-1]
	if bytes.IndexByte(s, '\\') < 0 {
		return s
	}
	for i := 0; i < len(s); {
		out, n, next := unescape(s, i)
		buf = append(buf, out[:n]...)
		i = next
	}
	return buf
}

// spells 报告 key 这个 JSON 字符串写的是不是 name。不管 key 有多长，它看的
// 字节都不超过 name 的长度的几倍：先比长短，再一边解转义一边比，在第一处
// 不同的地方停下。
func spells(key, name []byte) bool {
	s := key[1 : len(key)-1]
	switch {
	case len(s) < len(name) || len(s) > 6*len(name):
		return false // 转义只会让名字比它的写法短，最短到六分之一
	case len(s) == len(name):
		// 一样长：key 里没有转义才可能，那时两者逐字节相同。
		return bytes.Equal(s, name) && bytes.IndexByte(name, '\\') < 0
	}
	at := 0
	for i := 0; i < len(s); {
		out, n, next := unescape(s, i)
		if len(name)-at < n || !bytes.Equal(name[at:at+n], out[:n]) {
			return false
		}
		at, i = at+n, next
	}
	return at == len(name)
}

// unescape 读出 s[i] 处的一个字节或者一个转义，返回它所写的字节（out 的前
// n 个）和它之后的位置。
func unescape(s []byte, i int) (out [4]byte, n, next int) {
	if out[0] = s[i]; s[i] != '\\' {
		return out, 1, i + 1
	}
	i++
	switch s[i] {
	case 'b':
		out[0] = '\b'
	case 'f':
		out[0] = '\f'
	case 'n':
		out[0] = '\n'
	case 'r':
		out[0] = '\r'
	case 't':
		out[0] = '\t'
	case 'u':
		r := hex4(s[i+1:])
		i += 4
		if isHighSurrogate(r) && len(s)-i > 6 && s[i+1] == '\\' && s[i+2] == 'u' {
			if low := hex4(s[i+3:]); 0xDC00 <= low && low < 0xE000 {
				r = 0x10000 + (r-0xD800)<<10 + (low - 0xDC00)
				i += 6
			}
		}
		if 0xD800 <= r && r < 0xE000 { // 落单的代理项：utf8 不肯编码它
			out[0], out[1], out[2] = 0xE0|byte(r>>12), 0x80|byte(r>>6)&0x3F, 0x80|byte(r)&0x3F
			return out, 3, i + 1
		}
		return out, utf8.EncodeRune(out[:], r), i + 1
	default: // 引号、反斜杠、斜杠
		out[0] = s[i]
	}
	return out, 1, i + 1
}

func isHighSurrogate(r rune) bool { return 0xD800 <= r && r < 0xDC00 }

// hex4 是 s 开头四个十六进制数字所写的数。
func hex4(s []byte) (r rune) {
	for _, c := range s[:4] {
		switch {
		case isDigit(c):
			r = r<<4 | rune(c-'0')
		default:
			r = r<<4 | rune(c|0x20-'a'+10)
		}
	}
	return r
}

// quote 把一个名字作为 JSON 字符串追加到 buf 后面。只转义非转义不可的：
// 引号、反斜杠和控制字符；其余的字节原样写出，所以 unquote 读回来的就是
// 这个名字。
func quote(buf, name []byte) []byte {
	const hex = "0123456789abcdef"
	buf = append(buf, '"')
	for i := 0; i < len(name); i++ {
		switch c := name[i]; {
		case c == '"' || c == '\\':
			buf = append(buf, '\\', c)
		case c == '\n':
			buf = append(buf, '\\', 'n')
		case c == '\r':
			buf = append(buf, '\\', 'r')
		case c == '\t':
			buf = append(buf, '\\', 't')
		case c < 0x20:
			buf = append(buf, '\\', 'u', '0', '0', hex[c>>4], hex[c&0xF])
		default:
			buf = append(buf, c)
		}
	}
	return append(buf, '"')
}
