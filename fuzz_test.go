package jpatch

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

// FuzzCheck：check 认定的 JSON 与 encoding/json 的 Valid 认定的完全相同，
// 而且它返回的值就是文本去掉两边空白之后的样子。
func FuzzCheck(f *testing.F) {
	u := "\\" + "u" // 一个 JSON unicode 转义，这样拼写是为了它在到这里的途中不被任何东西解码
	for _, seed := range []string{
		``, `null`, ` {"a":[1,2,{"b":null}],"c":"d\"\\` + u + `00e9"} `, `[1.5e-3,-0,true,false]`, `{"a":1,}`, `[`, `"` + u + `d83d` + u + `de00"`, `"` + u + `d83d"`,
		`{"a":{"b":{"c":{}}}}`, "\xef\xbb\xbf{}", `01`, `{"k":"` + strings.Repeat("x", 80) + `","l":[` + strings.Repeat("1,", 140) + `2]}`,
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		n, err := (&text{data: data}).check(MaxDepth)
		if want := json.Valid(data); (err == nil) != want {
			t.Fatalf("check says %v of %q, encoding/json says %v", err, data, want)
		}
		if err != nil {
			return
		}
		if got, want := data[n.start:n.end], bytes.Trim(data, " \t\r\n"); !bytes.Equal(got, want) {
			t.Fatalf("check gave %q of %q", got, data)
		}
		// 记下来的每个容器，都到它真正闭合的地方为止，成员也数得对。
		for _, s := range n.in.spans {
			if s.end-s.start < minSpan || !json.Valid(data[s.start:s.end]) || (data[s.start] != '{' && data[s.start] != '[') {
				t.Fatalf("the span %d:%d of %q", s.start, s.end, data)
			}
			if want := membersIn(data[s.start:s.end]); s.n != want {
				t.Fatalf("the span %d:%d of %q is counted as %d members, it has %d", s.start, s.end, data, s.n, want)
			}
		}
	})
}

// FuzzWrites：在任意文档上、任意路径上做两次任意的写入。写入成功与否只取决
// 于它自己：文档是 JSON、路径以 "/" 开头而且写得对、值是 JSON，就成功。结果一定
// 是 JSON，一定与用直白的方式（见 plainly）做同样的写入得到的相同，失败的
// 写入一定不改动文档。
func FuzzWrites(f *testing.F) {
	u := "\\" + "u"
	for _, seed := range []struct {
		doc, path, body, path2, body2 string
		merge, merge2                 bool
	}{
		{`{"a":{"b":1},"c":[1,2]}`, "/a", `{"b":null,"d":{"e":null,"f":2}}`, "/a/d/g", `[null]`, true, false},
		{`{"a":1,"a":2}`, "/", `{"a":{"x":1},"a":{"y":null}}`, "/a", `null`, true, true},
		{` [1, 2] `, "/0/1", ` {"k": "v"} `, "/", `{"0":{"1":null}}`, false, true},
		{`{"":{"":1},"a/b":2}`, "//", `2`, "", `{"a":1}`, false, true},
		{`{"a/b":2,"m~n":3}`, "/a~1b", `2`, "/x/", `{"a/b":null,"m~n":{}}`, false, true},
		{``, "/a.b/c-d", `1`, "/a.b", `{"c-d":null,"n":{}}`, false, true},
		{`{"caf` + u + `00e9":1,"x":{"long":"` + strings.Repeat("y", 70) + `"}}`, "/café", `2`, "/x", `{"long":null}`, false, true},
		{`{"a":1}`, "a", `1`, "/a", `{`, false, true},
	} {
		f.Add([]byte(seed.doc), seed.path, []byte(seed.body), seed.merge, seed.path2, []byte(seed.body2), seed.merge2)
	}
	// 太深的值：单独来看就太深的、放到路径之下才太深的、还没等到写坏的地方
	// 就已经太深的。
	deep := strings.Repeat("[", MaxDepth)
	f.Add([]byte(`{}`), "/", []byte(deep+"["+"]"+strings.Repeat("]", MaxDepth)), false, "/a", []byte(deep+strings.Repeat("]", MaxDepth)), true)
	f.Add([]byte(`{}`), "/a/b", []byte(deep+"x"), false, "/", []byte(deep+"[x"), true)
	// 一个 float64 放不下的数字后面，同一个名字出现两次。
	f.Add([]byte(`{"a":1}`), "/", []byte(`{"n":1e400,"a":{"x":1},"a":{"y":2}}`), true, "/b", []byte(`{"n":-1E999,"k":[],"k":{}}`), true)
	f.Fuzz(func(t *testing.T, doc []byte, path string, body []byte, merge bool, path2 string, body2 []byte, merge2 bool) {
		d, err := Parse(doc)
		blank := len(bytes.Trim(doc, " \t\r\n")) == 0
		if wantOK := blank || json.Valid(doc); (err == nil) != wantOK || (err != nil && !errors.Is(err, ErrDocument)) {
			t.Fatalf("Parse(%q): %v", doc, err)
		}
		if err != nil {
			return
		}
		// 直白的那一边要把文本解码成 Go 值，所以只在解码不丢东西的时候才比：
		// 文本是 UTF-8，没有代理项的转义（落单的会被读成 U+FFFD），名字是
		// UTF-8。
		plain := func(texts ...[]byte) bool {
			for _, text := range texts {
				if !utf8.Valid(text) || bytes.Contains(bytes.ToLower(text), []byte(`\ud`)) {
					return false
				}
			}
			return true
		}
		// 补丁里同一个名字出现两次时也不比：这里是一个接一个地应用，解码成 Go
		// 值则只剩后一个，而 RFC 说这种补丁的结果没有定义。
		comparable := plain(doc, body, body2, []byte(path), []byte(path2)) && !namesTwice(body) && !namesTwice(body2)
		var want any
		if comparable && !blank {
			if want, err = decoded(string(doc)); err != nil {
				t.Fatalf("decode %q: %v", doc, err)
			}
		}
		for _, w := range []write{{merge, path, string(body)}, {merge2, path2, string(body2)}} {
			before := d.String()
			names, pathErr := split(nil, w.path)
			err := w.applyTo(d)
			switch {
			case pathErr != nil:
				if !errors.Is(err, ErrPath) {
					t.Fatalf("%v: %v; want ErrPath", w, err)
				}
			case len(names)+nesting([]byte(w.body)) > MaxDepth:
				// 值在这么多名字之下放不下。它要是还写坏了，报的是先遇到的那
				// 一样：太深，或者不是 JSON。（json.Valid 管不了这里：它把
				// 太深的值也说成不是 JSON。）
				if !errors.Is(err, ErrTooDeep) && !(errors.Is(err, ErrValue) && !json.Valid([]byte(w.body))) {
					t.Fatalf("%.80v: %v; want ErrTooDeep", w, err)
				}
			case !json.Valid([]byte(w.body)):
				if !errors.Is(err, ErrValue) {
					t.Fatalf("%.80v: %v; want ErrValue", w, err)
				}
			case err != nil:
				t.Fatalf("on %q, %v: %v", before, w, err)
			}
			got := d.String()
			if !json.Valid([]byte(got)) {
				t.Fatalf("on %q, %v left a document that is not JSON: %q", before, w, got)
			}
			if d.root.size() != len(got) {
				t.Fatalf("on %q, after %v the document is %d bytes and is measured as %d", before, w, len(got), d.root.size())
			}
			if err != nil {
				if got != before {
					t.Fatalf("on %q, %v failed and left %q", before, w, got)
				}
				continue
			}
			if comparable {
				want = plainly(want, names, w)
				wantText, err := json.Marshal(want)
				if err != nil {
					t.Fatal(err)
				}
				if !sameJSON(got, string(wantText)) {
					t.Fatalf("on %q, %v\n  got  %q\n  want %q", before, w, got, wantText)
				}
			}
			// 从文本重新开始，结果也一样：Document 里的状态与它写出来的文本
			// 说的是同一份文档。
			again, err := Parse([]byte(got))
			if err != nil || again.String() != got {
				t.Fatalf("the document %q, parsed again: %v, %v", got, again, err)
			}
		}
	})
}

// namesTwice 报告 text 里是否有哪个对象把同一个名字写了两次。
func namesTwice(text []byte) bool {
	dec := json.NewDecoder(bytes.NewReader(text))
	dec.UseNumber()            // 否则 1e400 这样的数字会让它读不下去，后面的重名就看不到了
	var open []map[string]bool // 每个还没闭合的容器；数组是 nil
	name := false              // 下一个记号是不是成员的名字
	for {
		token, err := dec.Token()
		if err != nil {
			return false
		}
		switch token := token.(type) {
		case json.Delim:
			switch token {
			case '{':
				open = append(open, map[string]bool{})
			case '[':
				open = append(open, nil)
			default:
				open = open[:len(open)-1]
			}
		case string:
			if name {
				if open[len(open)-1][token] {
					return true
				}
				open[len(open)-1][token] = true
				name = false
				continue
			}
		}
		name = len(open) > 0 && open[len(open)-1] != nil
	}
}

// membersIn 数出 container 这个数组或对象直接包含多少个成员（或者项）。
func membersIn(container []byte) (n int) {
	dec := json.NewDecoder(bytes.NewReader(container))
	dec.Token() // "{" 或 "["
	for dec.More() {
		if container[0] == '{' {
			dec.Token() // 成员的名字
		}
		var value json.RawMessage
		if dec.Decode(&value) != nil {
			return -1
		}
		n++
	}
	return n
}

// nesting 数出 text 里的数组和对象最深嵌套到第几层，字符串里的括号不算。
// text 不必是合法的 JSON：只要括号是配对的，写坏的地方之前数得都对。
func nesting(text []byte) (deepest int) {
	depth, inString := 0, false
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case inString && c == '\\':
			i++
		case c == '"':
			inString = !inString
		case inString:
		case c == '[' || c == '{':
			if depth++; depth > deepest {
				deepest = depth
			}
		case (c == ']' || c == '}') && depth > 0:
			depth--
		}
	}
	return deepest
}
