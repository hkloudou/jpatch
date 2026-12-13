package jpatch

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// check 检查 s 这段文本。
func check(s string, room int) (node, error) { return (&text{data: []byte(s)}).check(room) }

// valid 报告 check 是否认为 s 是合法的 JSON。
func valid(s string) bool {
	_, err := check(s, MaxDepth)
	return err == nil
}

// TestCheck_AgreesWithEncodingJSON：check 认定的 JSON 与 encoding/json 的
// Valid 认定的完全相同。先是一批各有讲究的文本，再是由 JSON 的每种记号
// 拼出来的所有短文本，一个不漏。
func TestCheck_AgreesWithEncodingJSON(t *testing.T) {
	u := "\\" + "u"
	for _, s := range []string{
		``, ` `, `null`, ` null `, "\tnull\r\n", `nul`, `nulll`, `Null`, `true`, `false`, `tru`, `fals`, `truefalse`,
		`0`, `-0`, `-`, `00`, `01`, `-01`, `1`, `10`, `1.`, `.1`, `1.0`, `1.00`, `-1.5`, `1e1`, `1E1`, `1e+1`, `1e-1`, `1e`, `1e+`,
		`1.e1`, `1.5e10`, `0e0`, `0.0e-0`, `+1`, `1 2`, `1,2`, `0x10`, `1_000`, `Infinity`, `NaN`, `-Infinity`, `1e400`,
		`""`, `"a"`, `"`, `"a`, `"a"b`, `"\""`, `"\\"`, `"\\\"`, `"\\\\"`, `"\/"`, `"\b\f\n\r\t"`, `"\a"`, `"\x41"`, `"\'"`, `'a'`,
		`"` + u + `0041"`, `"` + u + `004"`, `"` + u + `004g"`, `"` + u + `"`, `"` + u + `d83d"`, `"` + u + `D83D` + u + `DE00"`, `"` + u + `ABCD` + u + `abcd"`,
		"\"a\tb\"", "\"a\nb\"", "\"a\x00b\"", "\"a\x1fb\"", "\"a\x7fb\"", "\"a\xffb\"", "\"\xc3\x28\"", `"café"`, "\"\u2028\"",
		`[]`, `[ ]`, `[1]`, `[1,2]`, `[1,]`, `[,1]`, `[1 2]`, `[`, `]`, `[]]`, `[[]`, `[[]]`, `[1,[2,[3]]]`, `[null,true,false,"s",1,{}]`,
		`{}`, `{ }`, `{"a":1}`, `{"a":1,"b":2}`, `{"a":1,}`, `{,"a":1}`, `{"a"}`, `{"a":}`, `{"a" 1}`, `{a:1}`, `{1:2}`, `{"a":1 "b":2}`,
		`{"a":1}}`, `{{}}`, `{"a":{"b":{"c":[{}]}}}`, `{"a":1,"a":2}`, `{"":0}`, `{"a":1}x`, `{"a":1} {"b":2}`, `[1]{}`, `{}[]`,
		`{"a":[1,2}`, `["a":1]`, `[}`, `{]`, `{"a":[}`, "\ufeff{}", "{}\x00", "\v{}", "{}\f", `/**/{}`, `{} //`,
		`{"k":"v"` + strings.Repeat(` `, 100) + `}`, `[` + strings.Repeat(`{"a":[1,"x"]},`, 30) + `0]`,
	} {
		if got, want := valid(s), json.Valid([]byte(s)); got != want {
			t.Errorf("check says %v of %q, encoding/json says %v", got, s, want)
		}
	}

	tokens := []string{`{`, `}`, `[`, `]`, `,`, `:`, ` `, `"`, `\`, `a`, `u`, `0`, `1`, `-`, `.`, `e`, `null`, `true`, `"k"`, `"\""`}
	var all func(prefix string, more int)
	count := 0
	all = func(prefix string, more int) {
		if got, want := valid(prefix), json.Valid([]byte(prefix)); got != want {
			t.Fatalf("check says %v of %q, encoding/json says %v", got, prefix, want)
		}
		if count++; more > 0 {
			for _, token := range tokens {
				all(prefix+token, more-1)
			}
		}
	}
	all("", 4)
	if count < 150_000 {
		t.Errorf("only %d texts were compared", count)
	}
}

// TestCheck_Depth：嵌套的上限就是 encoding/json 的上限，数组和对象都算，
// 并排的不算。
func TestCheck_Depth(t *testing.T) {
	arrays := func(n int) string { return strings.Repeat("[", n) + strings.Repeat("]", n) }
	objects := func(n int) string { return strings.Repeat(`{"k":`, n) + "0" + strings.Repeat("}", n) }
	mixed := func(n int) string { return strings.Repeat(`[{"k":`, n/2) + `""` + strings.Repeat("}]", n/2) }
	for _, s := range []string{
		arrays(MaxDepth), arrays(MaxDepth + 1), objects(MaxDepth), objects(MaxDepth + 1), mixed(MaxDepth), mixed(MaxDepth + 2),
		`[` + strings.Repeat(arrays(100)+",", 200) + arrays(MaxDepth-1) + `]`, `[` + arrays(MaxDepth-1) + "," + arrays(MaxDepth) + `]`,
	} {
		if got, want := valid(s), json.Valid([]byte(s)); got != want {
			t.Errorf("check says %v of a text of %d bytes beginning %.20s, encoding/json says %v", got, len(s), s, want)
		}
	}
	for _, tt := range []struct {
		value string
		room  int
		fits  bool
	}{
		{`0`, 0, true}, {`"s"`, 0, true}, {`[]`, 0, false}, {`{}`, 0, false}, {`[]`, 1, true}, {`{"a":[]}`, 1, false}, {`{"a":[]}`, 2, true},
		{`[[],[],{}]`, 2, true}, {`[[],[[]],{}]`, 2, false}, {arrays(64), 64, true}, {arrays(65), 64, false}, {arrays(66), 65, false},
	} {
		if _, err := check(tt.value, tt.room); (err == nil) != tt.fits || (err != nil && err != errDeep) {
			t.Errorf("%s in %d levels: %v", tt.value, tt.room, err)
		}
	}
}

// members 用 reader 读出 raw 这个对象的成员，名字和值之间加一个 "="。
func members(t *testing.T, raw string) []string {
	t.Helper()
	root, err := check(raw, MaxDepth)
	if err != nil {
		t.Fatalf("check(%s): %v", raw, err)
	}
	var out []string
	for r := read(root.in, root.start); ; {
		key, value, ok := r.name()
		if !ok {
			if value != root.end {
				t.Errorf("%s: the reader ends at %d, the object at %d", raw, value, root.end)
			}
			return out
		}
		end := root.in.valueEnd(value)
		r.after(end)
		out = append(out, string(key)+"="+string(root.in.data[value:end]))
	}
}

// TestReader：reader 交出每个成员的名字和值，就是它们在文本里的那一段。
func TestReader(t *testing.T) {
	long := `[` + strings.Repeat(`{"x":[1,2,"]}"]},`, 40) + `{"}":"{"}]` // 大到会记进 spans
	for raw, want := range map[string][]string{
		`{}`:                              nil,
		`{ }`:                             nil,
		`{"a":1}`:                         {`"a"=1`},
		` { "a" : 1 , "b" : [ 1 , 2 ] } `: {`"a"=1`, `"b"=[ 1 , 2 ]`},
		`{"a":"}","b":"\"","c":"\\"}`:     {`"a"="}"`, `"b"="\""`, `"c"="\\"`},
		`{"a\"b":{"c":"}"},"d":[{"e":"]"}],"f":null}`:  {`"a\"b"={"c":"}"}`, `"d"=[{"e":"]"}]`, `"f"=null`},
		`{"n":-1.5e+10,"t":true,"f":false,"z":null}`:   {`"n"=-1.5e+10`, `"t"=true`, `"f"=false`, `"z"=null`},
		"{\"a\"\n:\n1\n,\n\"b\"\n:\n2\n}":              {`"a"=1`, `"b"=2`},
		`{"a":1,"a":2}`:                                {`"a"=1`, `"a"=2`},
		`{"long":` + long + `,"after":[` + long + `]}`: {`"long"=` + long, `"after"=[` + long + `]`},
	} {
		got := members(t, raw)
		if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
			t.Errorf("the members of %s:\n  got  %q\n  want %q", raw, got, want)
		}
	}
}

// TestSpans：记下来的只有大的容器，按开头的位置排列，各自到它闭合的地方
// 为止。
func TestSpans(t *testing.T) {
	small := `{"a":[1,2,3],"b":{"c":"d"}}`
	big := `[` + strings.Repeat(`"0123456789",`, 30) + small + `]`
	raw := ` {"s":` + small + `,"b":` + big + `,"e":[],"bb":[` + big + `,` + big + `]}`
	root, err := check(raw, MaxDepth)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	var counts []int
	last := -1
	for _, s := range root.in.spans {
		if s.start <= last {
			t.Errorf("the spans are out of order at %d", s.start)
		}
		last = s.start
		got = append(got, raw[s.start:s.end])
		counts = append(counts, s.n)
	}
	if want := []string{raw[1:], big, `[` + big + `,` + big + `]`, big, big}; strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	// 每个容器直接包含的成员数：嵌在里面的不算。
	if want := []int{4, 31, 2, 31, 31}; !reflect.DeepEqual(counts, want) {
		t.Errorf("the spans count %v members, want %v", counts, want)
	}
	if len(small) >= minSpan || len(big) < minSpan {
		t.Fatalf("the test's containers are %d and %d bytes, around a minSpan of %d", len(small), len(big), minSpan)
	}
}

// TestReadingIsLinearInTheText：一份嵌套了 MaxDepth 层、最里面有一大块内容
// 的文档，一层一层打开到底；一份同样的补丁合并进去。两者都只是把文本读
// 一遍。要是每打开一层都把它里面的内容再走一遍，这里要走上 MaxDepth 遍，
// 几十 GB，测试会跑上几分钟。
func TestReadingIsLinearInTheText(t *testing.T) {
	payload := `[` + strings.Repeat(`{"k":[1,2,3]},`, 100_000) + `0]` // 1.4 MB，自己有三层
	const levels = MaxDepth - 4                                       // 再留一层给补丁的 "new"
	deep := strings.Repeat(`{"k":`, levels) + `{"p":` + payload + `}` + strings.Repeat("}", levels)
	path := strings.Repeat("/k", levels)
	begun := time.Now()

	d, err := Parse([]byte(deep))
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Replace(path+"/new", []byte(`1`)); err != nil { // 沿路径打开到底
		t.Fatal(err)
	}
	out := d.Bytes()
	if want := len(deep) + len(`,"new":1`); len(out) != want || !json.Valid(out) {
		t.Errorf("a replace at the bottom: %d bytes, want %d", len(out), want)
	}

	d, err = Parse([]byte(deep))
	if err != nil {
		t.Fatal(err)
	}
	patch := strings.Repeat(`{"k":`, levels) + `{"new":` + payload + `}` + strings.Repeat("}", levels)
	if err := d.MergePatch("/", []byte(patch)); err != nil { // 由补丁打开到底
		t.Fatal(err)
	}
	if out, want := d.Bytes(), len(deep)+len(`,"new":`)+len(payload); len(out) != want || !json.Valid(out) {
		t.Errorf("a patch at the bottom: %d bytes, want %d", len(out), want)
	}
	if took := time.Since(begun); took > 20*time.Second {
		t.Errorf("it took %v", took)
	}
}

// TestUnquote：名字读出来就是 encoding/json 读出来的那个字符串——只要它读得
// 出来。读不出来的（见 unquote）各自保持不同。
func TestUnquote(t *testing.T) {
	u := "\\" + "u"
	for _, key := range []string{
		`""`, `"a"`, `"a b"`, `"café"`, `"caf` + u + `00e9"`, `"caf` + u + `00E9"`, `"\"\\\/\b\f\n\r\t"`, `"` + u + `0000"`, `"` + u + `001f` + u + `007F"`,
		`"` + u + `d83d` + u + `de00"`, `"` + u + `D83D` + u + `DE00x"`, `"x` + u + `d83d` + u + `de00` + u + `d83d` + u + `de01"`, `"` + u + `ffff` + u + `fffd"`,
		`"a\\` + u + `0041"`, `"\\u0041"`, `"\\\\"`, `"` + string(rune(0x1F600)) + `"`, `"` + strings.Repeat(`\"long\"`, 40) + `"`,
	} {
		var want string
		if err := json.Unmarshal([]byte(key), &want); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		if got := string(unquote(nil, []byte(key))); got != want {
			t.Errorf("unquote(%s) = %q, want %q", key, got, want)
		}
	}
	for key, want := range map[string]string{
		`"` + u + `d83d"`:              "\xed\xa0\xbd",
		`"` + u + `de00"`:              "\xed\xb8\x80",
		`"` + u + `d83dx"`:             "\xed\xa0\xbdx",
		`"` + u + `d83d` + u + `0041"`: "\xed\xa0\xbdA",
		`"` + u + `d83d` + u + `d83d"`: "\xed\xa0\xbd\xed\xa0\xbd",
		`"` + u + `de00` + u + `d83d"`: "\xed\xb8\x80\xed\xa0\xbd",
		`"` + u + `d83d\n"`:            "\xed\xa0\xbd\n",
		"\"a\xffb\"":                   "a\xffb",
	} {
		if got := string(unquote(nil, []byte(key))); got != want {
			t.Errorf("unquote(%s) = %q, want %q", key, got, want)
		}
	}
}

// TestQuote：不管名字里有什么，写出来的都是一个读回来就是它的 JSON 字符串，
// 而且只转义非转义不可的。
func TestQuote(t *testing.T) {
	for name, want := range map[string]string{
		"name":                      `"name"`,
		"":                          `""`,
		"a b":                       `"a b"`,
		"a.b/c$_~":                  `"a.b/c$_~"`,
		"<a&b>":                     `"<a&b>"`,
		`say "hi"`:                  `"say \"hi\""`,
		`back\slash`:                `"back\\slash"`,
		"tab\there":                 `"tab\there"`,
		"line\nbreak":               `"line\nbreak"`,
		"cr\rhere":                  `"cr\rhere"`,
		"café":                      `"café"`,
		string(rune(0x1F600)):       `"` + string(rune(0x1F600)) + `"`,
		string(rune(0x2028)):        `"` + string(rune(0x2028)) + `"`,
		"a" + string(rune(1)) + "b": `"a` + "\\" + `u0001b"`,
		"\x00\x08\x0c\x1f\x7f":      `"` + "\\" + `u0000` + "\\" + `u0008` + "\\" + `u000c` + "\\" + `u001f` + "\x7f" + `"`,
		"a\xffb":                    "\"a\xffb\"",
	} {
		got := string(quote([]byte("{"), []byte(name)))[1:]
		if got != want {
			t.Errorf("quote(%q) = %s, want %s", name, got, want)
		}
		if !json.Valid([]byte(got)) {
			t.Errorf("quote(%q) = %s is not JSON", name, got)
		}
		if back := string(unquote(nil, []byte(got))); back != name {
			t.Errorf("quote(%q) = %s reads back as %q", name, got, back)
		}
		if utf8.ValidString(name) {
			var std string
			if err := json.Unmarshal([]byte(got), &std); err != nil || std != name {
				t.Errorf("quote(%q) = %s reads back in encoding/json as %q, %v", name, got, std, err)
			}
		}
	}
}

// TestSpells：spells 说 key 写的是不是 name，与把 key 解出来再比的结果相同，
// 不管转义在哪里、哪一边更长。
func TestSpells(t *testing.T) {
	u := "\\" + "u"
	keys := []string{
		`""`, `"a"`, `"ab"`, `"abc"`, `"a\\b"`, `"a\\\\b"`, `"\\"`, `"\""`, `"\n"`, `"a\nb"`, `"\/"`, `"/"`,
		`"` + u + `0061"`, `"` + u + `0061b"`, `"a` + u + `0062"`, `"` + u + `0061` + u + `0062"`, `"caf` + u + `00e9"`, `"café"`, `"caf"`, `"cafe"`,
		`"` + u + `d83d` + u + `de00"`, `"` + string(rune(0x1F600)) + `"`, `"` + u + `d83d"`, `"` + u + `de00"`, `"` + u + `d83d` + u + `d83d"`,
		"\"\xed\xa0\xbd\"", "\"\xff\"", `"` + u + `fffd"`, `"` + u + `0000"`, `"` + u + `005c"`, `"` + u + `0022"`, `"` + u + `005cn"`,
		`"` + strings.Repeat("x", 100) + `"`, `"` + strings.Repeat(`\t`, 100) + `"`, `"` + strings.Repeat(u+`0041`, 100) + `"`,
	}
	names := []string{"", "a", "b", "ab", "abc", "a\\b", "a\\\\b", "\\", "\"", "\n", "\\n", "a\nb", "/", "café", "caf", "cafe", "caf\xc3",
		string(rune(0x1F600)), "\xed\xa0\xbd", "\xed\xb8\x80", "\xed\xa0\xbd\xed\xa0\xbd", "\xff", "\ufffd", "\x00", strings.Repeat("x", 100), strings.Repeat("x", 99),
		strings.Repeat("\t", 100), strings.Repeat("A", 100), strings.Repeat("A", 101), `\u0061`, `\n`}
	for _, key := range keys {
		if !json.Valid([]byte(key)) {
			t.Fatalf("the test's key %q is not a JSON string", key)
		}
		spelled := string(unquote(nil, []byte(key)))
		found := false
		for _, name := range append(names, spelled) {
			if got, want := spells([]byte(key), []byte(name)), spelled == name; got != want {
				t.Errorf("spells(%s, %q) = %v; the key spells %q", key, name, got, spelled)
			}
			found = found || spelled == name
		}
		if !found {
			t.Errorf("no name is spelled by %s", key)
		}
	}
}
