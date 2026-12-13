package jpatch

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// write 是测试里的一次写入：一次 Replace，或者一次 MergePatch。
type write struct {
	merge      bool
	path, body string
}

func replace(path, body string) write { return write{false, path, body} }
func patch(path, body string) write   { return write{true, path, body} }

func (w write) String() string {
	if w.merge {
		return fmt.Sprintf("a patch at %q: %s", w.path, w.body)
	}
	return fmt.Sprintf("a replace at %q: %s", w.path, w.body)
}

func (w write) applyTo(d *Document) error {
	if w.merge {
		return d.MergePatch(w.path, []byte(w.body))
	}
	return d.Replace(w.path, []byte(w.body))
}

// apply 把这些写入一个接一个地应用到 base 上。
func apply(base string, writes ...write) (string, error) {
	d, err := Parse([]byte(base))
	if err != nil {
		return "", err
	}
	for _, w := range writes {
		if err := w.applyTo(d); err != nil {
			return "", err
		}
	}
	return d.String(), nil
}

// merged 是 apply，写入必须都成功。
func merged(t *testing.T, base string, writes ...write) string {
	t.Helper()
	out, err := apply(base, writes...)
	if err != nil {
		t.Fatalf("on %s, %v: %v", base, writes, err)
	}
	if !json.Valid([]byte(out)) {
		t.Fatalf("on %s, %v: the result is not JSON: %s", base, writes, out)
	}
	return out
}

// sameJSON 报告 a 和 b 是否是同一个 JSON 值：成员顺序不限，不计空白，数字
// 按写出来的样子比较。
func sameJSON(a, b string) bool {
	decode := func(s string) (v any, ok bool) {
		dec := json.NewDecoder(strings.NewReader(s))
		dec.UseNumber()
		return v, dec.Decode(&v) == nil
	}
	x, okX := decode(a)
	y, okY := decode(b)
	return okX && okY && reflect.DeepEqual(x, y)
}

func TestReplace(t *testing.T) {
	for _, tt := range []struct{ name, base, path, body, want string }{
		{"the whole document", `{"old":"data"}`, "/", `{"new":"data"}`, `{"new":"data"}`},
		{"a field", `{"user":{"name":"Alice","age":30}}`, "/user/name", `"Bob"`, `{"user":{"name":"Bob","age":30}}`},
		{"a field four levels down", `{"data":{"user":{"profile":{"city":"LA"}}}}`, "/data/user/profile/city", `"NYC"`,
			`{"data":{"user":{"profile":{"city":"NYC"}}}}`},
		{"an object where a string was", `{"user":"simple"}`, "/user", `{"name":"Alice","age":30}`, `{"user":{"name":"Alice","age":30}}`},
		{"an array where null was", `{"items":null}`, "/items", `[1,2,3]`, `{"items":[1,2,3]}`},
		{"a number", `{"user":{"age":30}}`, "/user/age", `31`, `{"user":{"age":31}}`},
		{"null is a value like any other", `{"user":{"name":"Alice"}}`, "/user/name", `null`, `{"user":{"name":null}}`},
		{"a field that is not there is added last", `{"existing":"data"}`, "/newField", `"new value"`, `{"existing":"data","newField":"new value"}`},
		{"the objects on the way are made", `{}`, "/a/b/c", `1`, `{"a":{"b":{"c":1}}}`},
		{"a value is taken whole, its nulls included", `{"user":1}`, "/user", `{"a":null,"b":[{"c":null}]}`, `{"user":{"a":null,"b":[{"c":null}]}}`},
		{"the space around a value is dropped, the space inside it kept", `{}`, "/a", " [1, 2]\n", `{"a":[1, 2]}`},
		{"the space around the document is dropped too", " \n{\"k\":1}\t", "/a", `1`, `{"k":1,"a":1}`},
		{"on no document at all", ``, "/a", `1`, `{"a":1}`},
	} {
		if got := merged(t, tt.base, replace(tt.path, tt.body)); got != tt.want {
			t.Errorf("%s: got %s, want %s", tt.name, got, tt.want)
		}
		if got, err := Replace([]byte(tt.base), tt.path, []byte(tt.body)); err != nil || string(got) != tt.want {
			t.Errorf("%s: Replace gave %s, %v; want %s", tt.name, got, err, tt.want)
		}
	}
}

// TestSlashIsTheOnlySeparator：路径只在 "/" 处拆开，别处都不拆，所以 "."
// 或 "-" 是名字的一部分。"/a.b" 是名为 "a.b" 的成员，"/a/b" 是成员 "a" 的
// 成员 "b"：这是两个不同的位置，写入其中一个不会动另一个。名字原样使用，
// 没有转义；别的字符是什么都行。
func TestSlashIsTheOnlySeparator(t *testing.T) {
	const base = `{"a":{"b":1},"a.b":{"old":true}}`
	for _, tt := range []struct {
		name  string
		write write
		want  string
	}{
		{"a replace at /a/b", replace("/a/b", `9`), `{"a":{"b":9},"a.b":{"old":true}}`},
		{"a replace at /a.b", replace("/a.b", `9`), `{"a":{"b":1},"a.b":9}`},
		{"a patch at /a/b", patch("/a/b", `{"x":1}`), `{"a":{"b":{"x":1}},"a.b":{"old":true}}`},
		{"a patch at /a.b", patch("/a.b", `{"x":1}`), `{"a":{"b":1},"a.b":{"old":true,"x":1}}`},
		{"below a name with a dot", replace("/a.b/c.d", `9`), `{"a":{"b":1},"a.b":{"old":true,"c.d":9}}`},
		{"a name with a dot that is not there", replace("/v1.2", `9`), `{"a":{"b":1},"a.b":{"old":true},"v1.2":9}`},
		{"a name with a hyphen", replace("/a-b", `9`), `{"a":{"b":1},"a.b":{"old":true},"a-b":9}`},
		{"a name with a space, a quote and a backslash", replace("/a b\"\\", `9`), `{"a":{"b":1},"a.b":{"old":true},"a b\"\\":9}`},
		{"a name that is not ASCII", replace("/名字/é", `9`), `{"a":{"b":1},"a.b":{"old":true},"名字":{"é":9}}`},
		{"a name that reads like a number or a wildcard", replace("/0/*/#", `9`), `{"a":{"b":1},"a.b":{"old":true},"0":{"*":{"#":9}}}`},
	} {
		if got := merged(t, base, tt.write); got != tt.want {
			t.Errorf("%s: got %s, want %s", tt.name, got, tt.want)
		}
	}
}

// TestAnArrayIsAWhole：路径不指数组的某一项。数组下面的 "0" 是一个名字，
// 而数组和任何不是对象的值一样，挡在路上就变成对象。
func TestAnArrayIsAWhole(t *testing.T) {
	const base = `{"list":[10,20,30]}`
	if got, want := merged(t, base, replace("/list/0", `9`)), `{"list":{"0":9}}`; got != want {
		t.Errorf("a replace below an array: got %s, want %s", got, want)
	}
	if got, want := merged(t, base, patch("/list/-", `{"a":1}`)), `{"list":{"-":{"a":1}}}`; got != want {
		t.Errorf("a patch below an array: got %s, want %s", got, want)
	}
	if got, want := merged(t, `[1,2]`, replace("/0", `9`)), `{"0":9}`; got != want {
		t.Errorf("a replace into a document that is an array: got %s, want %s", got, want)
	}
}

// TestWhatIsInTheWayBecomesAnObject：写到一个不是对象的值的下面时，不管
// 那个值原来是什么，它都会被换成一个对象；写进一份不是对象的文档时也一样。
// 这样的每个序列都由各自合法的写入组成，所以其中任何一个都不能失败。
func TestWhatIsInTheWayBecomesAnObject(t *testing.T) {
	for _, inTheWay := range []string{`5`, `"s"`, `true`, `null`, `[1,2]`, `[]`} {
		base := `{"user":` + inTheWay + `,"k":1}`
		if got, want := merged(t, base, replace("/user/name", `"x"`)), `{"user":{"name":"x"},"k":1}`; got != want {
			t.Errorf("replace below %s: got %s, want %s", inTheWay, got, want)
		}
		if got, want := merged(t, base, patch("/user/name", `{"a":1}`)), `{"user":{"name":{"a":1}},"k":1}`; got != want {
			t.Errorf("patch below %s: got %s, want %s", inTheWay, got, want)
		}
		if got, want := merged(t, inTheWay, replace("/name", `"x"`)), `{"name":"x"}`; got != want {
			t.Errorf("replace into the document %s: got %s, want %s", inTheWay, got, want)
		}
		if got, want := merged(t, `{}`, replace("/", inTheWay), patch("/a/b", `{"c":1}`)), `{"a":{"b":{"c":1}}}`; got != want {
			t.Errorf("the document replaced by %s, then patched below: got %s, want %s", inTheWay, got, want)
		}
	}
}

// TestWhatAWriteDoesNotTouchStaysAsWritten：没有写入进入的成员，出来时和
// 进去时逐字节相同。这里的每个值，到 Go 值里走一个来回都会变，或者可能会
// 变。
func TestWhatAWriteDoesNotTouchStaysAsWritten(t *testing.T) {
	u := "\\" + "u" // 一个 JSON unicode 转义，这样拼写是为了它在到这里的途中不被任何东西解码
	for _, value := range []string{
		`12345678901234567890`,              // 超出 int64
		`9007199254740993`,                  // 超出 float64 能精确表示的范围
		`1.50`, `0.10`, `1e3`, `1E+2`, `-0`, // 数字类型保留不住的写法
		`1e400`, // 超出 float64
		`3.141592653589793238462643383279`,
		`[]`, `{}`, `null`, `{"a":null,"b":[null]}`,
		`"<a href=\"x\">&</a>"`,              // HTML 安全的编码器会转义的字符
		`"caf` + u + `00e9"`,                 // 本可以直接写成字符的转义
		`"café"`,                             // 以及这个字符本身
		`"` + u + `d83d` + u + `de00"`,       // 一个代理对
		`"` + u + `d83d"`,                    // 半个代理对：根本不是一个字符
		"\"a\xffb\"",                         // 一个不是 UTF-8 的字节
		`"a\/b"`,                             // 一个并非必需的转义
		"\"a" + string(rune(0x2028)) + "b\"", // 有些编码器会转义的字符
		`{"z":1,"a":2,"m":3}`,                // 成员不按字母顺序排列
		`{ "a" : [ 1 , 2 ] }`,                // 空白
		`{"a":1,"a":2}`,                      // 同一个名字出现两次
		`{"":1,"a.b":2,"c/d":3}`,             // 路径里要转义才写得出来的名字
	} {
		base := `{"k":` + value + `,"z":1}`
		for _, w := range []write{
			replace("/t", `1`),     // 另一个字段
			patch("/", `{"t":1}`),  // 整份文档
			patch("/o", `{"t":1}`), // 另一个字段
			replace("/o/p/q", `1`), // 另一个字段的下面
		} {
			if got, want := merged(t, base, w), `{"k":`+value+`,"z":1,`; !strings.HasPrefix(got, want) {
				t.Errorf("%v, with %q in the document:\n  got  %q\n  want it to begin with %q", w, value, got, want)
			}
		}
	}
}

// TestNamesStayAsWritten：成员的名字和它的值一样，写出去时就是读进来时的
// 那段文本。名字是按它读出来的字符来找的，所以写法不同的同一个名字是同一个
// 成员；找到之后，名字保持文档里原来的写法。
func TestNamesStayAsWritten(t *testing.T) {
	u := "\\" + "u"
	base := `{"caf` + u + `00e9":1,"a\/b":2,"<&>":3,"tab\there":4,"` + u + `d83d` + u + `de00":5}`
	for _, tt := range []struct {
		name  string
		write write
		want  string
	}{
		{"the names of members no write named", replace("/new", `0`), base[:len(base)-1] + `,"new":0}`},
		{"a path finds a name written with an escape", replace("/café", `9`), strings.Replace(base, `:1`, `:9`, 1)},
		{"a patch finds it however the patch spells it", patch("/", `{"caf`+u+`00E9":9,"a/b":8,"`+string(rune(0x1F600))+`":7}`),
			`{"caf` + u + `00e9":9,"a\/b":8,"<&>":3,"tab\there":4,"` + u + `d83d` + u + `de00":7}`},
		{"a patch removes it however the patch spells it", patch("/", `{"`+u+`0063afé":null,"tab`+u+`0009here":null}`),
			`{"a\/b":2,"<&>":3,"` + u + `d83d` + u + `de00":5}`},
		{"a new name from a patch is spelled as the patch spells it", patch("/", `{"n`+u+`00e9w":{"x\/y":1}}`),
			base[:len(base)-1] + `,"n` + u + `00e9w":{"x\/y":1}}`},
		{"a new name from a path is escaped only where it must be", replace("/q\"\\\n\x01é<", `0`),
			base[:len(base)-1] + `,"q\"\\\n` + u + `0001é<":0}`},
		// 名字里带 "/" 的成员没有路径，补丁照样找得到它。
		{"a name with a slash, by a patch", patch("/", `{"a/b":9}`), strings.Replace(base, `:2`, `:9`, 1)},
	} {
		if got := merged(t, base, tt.write); got != tt.want {
			t.Errorf("%s:\n  got  %s\n  want %s", tt.name, got, tt.want)
		}
	}
}

// TestNamesThatCannotBeReadStayApart：encoding/json 把名字里每个读不出来的
// 东西——落单的代理项转义、不是 UTF-8 的字节——都读成 U+FFFD，于是写法不同
// 的名字会变成同一个。在这里它们始终是不同的成员：打开这个对象不会因此
// 丢掉其中任何一个。
//
// 一个落单的代理项转义所写的名字，是这个代理项按 UTF-8 的办法编出来的三个
// 字节；把这三个字节直接写在文本里，写的是同一个名字。测试的最后一段说的
// 就是这个。
func TestNamesThatCannotBeReadStayApart(t *testing.T) {
	u := "\\" + "u"
	base := `{"` + u + `d83d":1,"` + u + `d83e":2,"` + u + `de00":3,"` + "\xff" + `":4,"` + "\xfe" + `":5,"` + u + `fffd":6}`
	if got, want := merged(t, base, replace("/k", `0`)), base[:len(base)-1]+`,"k":0}`; got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	// 而且每一个都能单独指到。
	if got, want := merged(t, base, patch("/", `{"`+u+`D83E":null}`), replace("/\xfe", `9`)),
		`{"`+u+`d83d":1,"`+u+`de00":3,"`+"\xff"+`":4,"`+"\xfe"+`":9,"`+u+`fffd":6}`; got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	// 一个代理项的转义，和它那三个字节直接写出来：同一个名字，两种写法，
	// 和 "caf" + u + "00e9" 与 "café" 一样。重名时以后一个为准。
	if got, want := merged(t, `{"`+u+`d83d":1,"k":0,"`+"\xed\xa0\xbd"+`":2}`, replace("/z", `0`)), `{"k":0,"`+"\xed\xa0\xbd"+`":2,"z":0}`; got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// TestMembersKeepTheirOrder：被写入的成员留在原位，新成员排到末尾，被删除
// 后又重新设置的成员也排到末尾。
func TestMembersKeepTheirOrder(t *testing.T) {
	const base = `{"z":1,"a":2,"m":3}`
	for _, tt := range []struct {
		name   string
		writes []write
		want   string
	}{
		{"replaced in place", []write{replace("/a", `9`)}, `{"z":1,"a":9,"m":3}`},
		{"patched in place", []write{patch("/", `{"a":9}`)}, `{"z":1,"a":9,"m":3}`},
		{"a new member is last", []write{replace("/b", `9`)}, `{"z":1,"a":2,"m":3,"b":9}`},
		{"a patch's new members come in its order", []write{patch("/", `{"m":null,"q":{"y":1,"x":2},"b":0}`)}, `{"z":1,"a":2,"q":{"y":1,"x":2},"b":0}`},
		{"removed and set again", []write{patch("/", `{"a":null}`), patch("/", `{"a":5}`)}, `{"z":1,"m":3,"a":5}`},
		{"everything removed", []write{patch("/", `{"z":null,"a":null,"m":null}`)}, `{}`},
	} {
		if got := merged(t, base, tt.writes...); got != tt.want {
			t.Errorf("%s: got %s, want %s", tt.name, got, tt.want)
		}
	}
}

// TestAValueThatIsNotJSONFails：写入的值来自外面，而 Replace 会把它原样
// 放进文档。不是 JSON 的值必须让写入失败，不论是哪种写入、在哪个路径：
// 否则文档也就不是 JSON 了。
func TestAValueThatIsNotJSONFails(t *testing.T) {
	for _, body := range []string{``, " \n", `{invalid`, `not json`, `{"a":1}garbage`, `{"a":1}{"b":2}`, `[1,`, `'a'`, "\v1", "1\f", "\xef\xbb\xbf1"} {
		for _, w := range []write{replace("/", body), replace("/f", body), patch("/", body), patch("/f/g", body)} {
			if out, err := apply(`{"x":1}`, w); !errors.Is(err, ErrValue) {
				t.Errorf("%v: %s, %v; want ErrValue", w, out, err)
			}
		}
		if out, err := Replace([]byte(`{"x":1}`), "/f", []byte(body)); !errors.Is(err, ErrValue) {
			t.Errorf("Replace with %q: %s, %v", body, out, err)
		}
		if out, err := MergePatch([]byte(`{"x":1}`), []byte(body)); !errors.Is(err, ErrValue) {
			t.Errorf("MergePatch with %q: %s, %v", body, out, err)
		}
	}
	// 错误说明值哪里不对。
	if _, err := apply(`{}`, replace("/f", `{"a":tru}`)); err == nil || !strings.Contains(err.Error(), "offset 8") {
		t.Errorf("the error must say where: %v", err)
	}
}

// TestAPathThatIsNotOneFails：路径以 "/" 开头，空串不是路径；名字不能是
// 空的；路径里不能有 "~"。
func TestAPathThatIsNotOneFails(t *testing.T) {
	for _, path := range []string{"", " ", " /", "a", "a/b", "//", "/a/", "//a", "/a//b", "///", "/a~1b", "/a~0b", "/~", "/a/b~", "user.name", "/a~", "/a~2b", "/~", "/a/~x/b"} {
		for _, w := range []write{replace(path, `1`), patch(path, `{"a":1}`)} {
			if out, err := apply(`{"x":1}`, w); !errors.Is(err, ErrPath) {
				t.Errorf("%v: %s, %v; want ErrPath", w, out, err)
			}
		}
	}
}

// TestADocumentIsNeverNestedDeeperThanItCanBeRead：encoding/json 最多读
// MaxDepth 层深的文档，再深就不读了。这么深的值单独来看是合法的，而写入会
// 把它放到路径的各个名字之下：这次写入会被拒绝，这样就不会合并出一份
// 标准库的解码器读不了的文档。
func TestADocumentIsNeverNestedDeeperThanItCanBeRead(t *testing.T) {
	arrays := func(n int) string { return strings.Repeat("[", n) + "0" + strings.Repeat("]", n) }
	objects := func(n int) string { return strings.Repeat(`{"k":`, n) + "0" + strings.Repeat("}", n) }
	for _, tt := range []struct {
		name  string
		write write
		fits  bool
	}{
		{"the deepest document there is, as the document", replace("/", arrays(MaxDepth)), true},
		{"one level more", replace("/", arrays(MaxDepth+1)), false},
		{"a field takes one level", replace("/a", arrays(MaxDepth-1)), true},
		{"so the deepest value does not fit under it", replace("/a", arrays(MaxDepth)), false},
		{"three names take three", replace("/a/b/c", arrays(MaxDepth-3)), true},
		{"and no less", replace("/a/b/c", arrays(MaxDepth-2)), false},
		{"a patch at a field", patch("/a", objects(200)), true},
		{"the deepest patch there is, of the document", patch("/", objects(MaxDepth)), true},
		{"a patch as deep, at a field", patch("/a", objects(MaxDepth)), false},
		{"a patch one level less deep, at a field", patch("/a", objects(MaxDepth-1)), true},
		{"an array in a patch counts too", patch("/a/b", `{"x":`+arrays(MaxDepth-2)+`}`), false},
		{"as many names as there are levels", replace(strings.Repeat("/k", MaxDepth), `0`), true},
		{"one name more, whatever the value", replace(strings.Repeat("/k", MaxDepth+1), `0`), false},
		{"as many names as there are levels, and a value with one of its own", replace(strings.Repeat("/k", MaxDepth), `[]`), false},
	} {
		out, err := apply(`{"z":1}`, tt.write)
		switch {
		case tt.fits && err != nil:
			t.Errorf("%s: %v", tt.name, err)
		case tt.fits:
			var doc any
			if err := json.Unmarshal([]byte(out), &doc); err != nil {
				t.Errorf("%s: written, and the document cannot be read: %v", tt.name, err)
			}
		case !errors.Is(err, ErrTooDeep):
			t.Errorf("%s: a document of %d bytes, %v; want ErrTooDeep", tt.name, len(out), err)
		}
	}
	// 文档本身也一样：太深的文档不是 encoding/json 读得了的 JSON。
	if _, err := Parse([]byte(arrays(MaxDepth))); err != nil {
		t.Errorf("the deepest document there is: %v", err)
	}
	if _, err := Parse([]byte(arrays(MaxDepth + 1))); !errors.Is(err, ErrDocument) {
		t.Errorf("a document one level deeper: %v; want ErrDocument", err)
	}
	// 文档里已经有的深度和写入的深度不相加：写入落在已有成员所在的位置。
	deep := objects(MaxDepth)
	if got := merged(t, deep, patch("/", objects(MaxDepth - 1)[:5*(MaxDepth-1)]+`{"x":1}`+strings.Repeat("}", MaxDepth-1))); !json.Valid([]byte(got)) {
		t.Error("a deep patch into a document as deep")
	}
}

// TestADocumentThatIsNotJSONFails：文档在 Parse 时整个检查，不管之后的写入
// 会不会碰到坏的那一处。不以 "{" 开头的坏文档、合法文档后面多出来的内容，
// 都在其内。
func TestADocumentThatIsNotJSONFails(t *testing.T) {
	for _, base := range []string{`{"a":`, `{"a":1`, `{"a" 1}`, `{"a":1,}`, `{1:2}`, `{"a":{"b":}}`, `{`, `[1,2,`, `{"a":1}corrupt`,
		`{"a":1}{"b":2}`, `nul`, `"a`, `01`, `{"k":{"deep":[1,{"x":tru}]}}`, "{\"a\":\"\x01\"}", `{"a":"\x"}`} {
		if d, err := Parse([]byte(base)); !errors.Is(err, ErrDocument) || d != nil {
			t.Errorf("Parse(%q): %v, %v; want ErrDocument", base, d, err)
		}
		if out, err := Replace([]byte(base), "/f", []byte(`1`)); !errors.Is(err, ErrDocument) {
			t.Errorf("Replace into %q: %s, %v", base, out, err)
		}
		if out, err := MergePatch([]byte(base), []byte(`{"f":1}`)); !errors.Is(err, ErrDocument) {
			t.Errorf("MergePatch into %q: %s, %v", base, out, err)
		}
	}
}

// TestAFailedWriteChangesNothing：失败的写入不改动文档，连路上的对象也
// 不建；之后的写入照常进行。
func TestAFailedWriteChangesNothing(t *testing.T) {
	const base = `{ "a" : {"b":[1, 2]}, "k":"s" }`
	d, err := Parse([]byte(base))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []write{
		replace("/a/new/deeper", `{broken`),
		patch("/a", `{"b":null,"c":1,"d":}`),
		patch("/", `{"k":null} trailing`),
		replace("no-slash", `1`),
		replace("/a/~2", `1`),
		replace("/a/", `1`),
		replace("", `1`),
		replace("/x/y", strings.Repeat("[", MaxDepth)+strings.Repeat("]", MaxDepth)),
	} {
		if err := w.applyTo(d); err == nil {
			t.Errorf("%v succeeded", w)
		}
		if got := d.String(); got != strings.TrimSpace(base) {
			t.Fatalf("after %v failed, the document is %s", w, got)
		}
	}
	if err := d.MergePatch("/a", []byte(`{"c":1}`)); err != nil || d.String() != `{"a":{"b":[1, 2],"c":1},"k":"s"}` {
		t.Errorf("a write after the failed ones: %s, %v", d, err)
	}
}

// TestBytesSharesMemoryWithNothing：Bytes 返回的文档归调用方，可以随意
// 修改。不管一次写入把它的值怎么用了——值成了文档本身、成了文档的一个
// 成员，还是成了补丁可以是的某种字面量——修改结果都不能改动这个值，也不能
// 改动原来的文档，也不能改动 Document 自己。
func TestBytesSharesMemoryWithNothing(t *testing.T) {
	for _, tt := range []struct{ name, path, body string }{
		{"of the document", "/", `{"a":1}`},
		{"of a field", "/f", `{"a":[1,2]}`},
		{"that is null", "/", `null`},
		{"that is a number", "/", `5`},
		{"that is a string", "/", `"hello"`},
		{"that is an array", "/", `[1,2]`},
	} {
		for _, merge := range []bool{false, true} {
			w := write{merge, tt.path, tt.body}
			base, body := []byte(`{"x":1}`), []byte(tt.body)
			d, err := Parse(base)
			if err != nil {
				t.Fatal(err)
			}
			if w.merge {
				err = d.MergePatch(w.path, body)
			} else {
				err = d.Replace(w.path, body)
			}
			if err != nil {
				t.Fatalf("%v: %v", w, err)
			}
			out := d.Bytes()
			want := string(out)
			for i := range out {
				out[i] = 'X'
			}
			if string(body) != tt.body || string(base) != `{"x":1}` || d.String() != want {
				t.Errorf("%v: changing the result changed the value to %s, the base to %s, the document to %s", w, body, base, d)
			}
		}
	}
	// 没有写入时也一样。
	base := []byte(`{"x":1}`)
	d, _ := Parse(base)
	d.Bytes()[0] = 'X'
	if string(base) != `{"x":1}` || d.String() != `{"x":1}` {
		t.Errorf("without a write: the base is %s, the document %s", base, d)
	}
}

// TestWithoutWritesTheDocumentIsAsItWas：只有两边的空白去掉了。
func TestWithoutWritesTheDocumentIsAsItWas(t *testing.T) {
	for base, want := range map[string]string{
		`{ "a" : 1 }`:          `{ "a" : 1 }`,
		" [1, 2]\n":            `[1, 2]`,
		`{"a":1,"a":2,"b":{}}`: `{"a":1,"a":2,"b":{}}`,
		`5`:                    `5`,
	} {
		if got := merged(t, base); got != want {
			t.Errorf("%q: got %q", base, got)
		}
	}
}

// TestNoDocumentAtAll：空的文档和零值的 Document 都是一份还不存在的文档。
// 没写入时它读作 null；写入把它当作一个不是对象的目标。
func TestNoDocumentAtAll(t *testing.T) {
	for _, base := range []string{``, ` `, "\n\t"} {
		if got := merged(t, base); got != `null` {
			t.Errorf("%q, unwritten: %s", base, got)
		}
		if got := merged(t, base, patch("/", `{"a":{"b":null,"c":1}}`)); got != `{"a":{"c":1}}` {
			t.Errorf("%q, patched: %s", base, got)
		}
	}
	var d Document
	if d.String() != `null` {
		t.Errorf("the zero Document: %s", &d)
	}
	if err := d.Replace("/a/b", []byte(`1`)); err != nil || d.String() != `{"a":{"b":1}}` {
		t.Errorf("the zero Document, written to: %s, %v", &d, err)
	}
	var e Document
	if err := e.MergePatch("/", []byte(`[1]`)); err != nil || e.String() != `[1]` {
		t.Errorf("the zero Document, patched: %s, %v", &e, err)
	}
}

// TestBytesIsExactlyAsLongAsItsMemory：结果归调用方保留，所以它占的内存
// 就是它的长度——而不是所有写进来过的内容的大小。五十次写入每次都替换
// 整个文档，留下的是一份文档那么多的内存，不是五十份。
func TestBytesIsExactlyAsLongAsItsMemory(t *testing.T) {
	body := `{"blob":"` + strings.Repeat("x", 10_000) + `"}`
	var replaced, patched, grown []write
	for i := 0; i < 50; i++ {
		replaced = append(replaced, replace("/", body))
		patched = append(patched, patch("/k", body))
		grown = append(grown, replace(fmt.Sprintf("/k%d", i), body))
	}
	for name, writes := range map[string][]write{
		"no write at all":                   nil,
		"the document replaced fifty times": replaced,
		"one field patched fifty times":     patched,
		"fifty fields added":                grown,
		"names that need escaping":          {patch("/", `{"a \"quoted\" key":1,"plain":2}`), replace("/q\"\n", `1`)},
		"members removed":                   {patch("/", `{"blob":null,"a":1,"b":{"c":null}}`), patch("/", `{"a":null}`)},
		"an object left empty":              {patch("/", `{"blob":null}`)},
	} {
		d, err := Parse([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range writes {
			if err := w.applyTo(d); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		if out := d.Bytes(); cap(out) != len(out) || d.root.size() != len(out) {
			t.Errorf("%s: %d bytes long in %d bytes of memory, measured as %d", name, len(out), cap(out), d.root.size())
		}
	}
}

// TestManyWritesAreOneReading：一份 Document 上的许多次写入，结果与把它们
// 一次一次、每次都从文本重新开始应用相同。
func TestManyWritesAreOneReading(t *testing.T) {
	writes := []write{
		replace("/a/b", `1`), patch("/", `{"a":{"c":[1,null]},"z":null}`), replace("/z", `{"y":null}`),
		patch("/z", `{"y":{"x":1},"w":2}`), replace("/a", `"s"`), patch("/a/b/c", `{"d":null,"e":{}}`), patch("/", `{"k":null}`),
	}
	const base = `{"k":[1,2],"z":0}`
	d, err := Parse([]byte(base))
	if err != nil {
		t.Fatal(err)
	}
	step := base
	for _, w := range writes {
		if err := w.applyTo(d); err != nil {
			t.Fatal(err)
		}
		if step = merged(t, step, w); d.String() != step {
			t.Fatalf("after %v: the document is %s, and written step by step %s", w, d, step)
		}
	}
	if want := `{"a":{"b":{"c":{"e":{}}}},"z":{"y":{"x":1},"w":2}}`; step != want {
		t.Errorf("got %s, want %s", step, want)
	}
}

// TestSlashIsTheDocument："/" 是文档本身。空串不是路径：一个没赋过值的路径
// 变量是空串，它要是指着整份文档，写进去的值就会悄悄把整份文档换掉。
func TestSlashIsTheDocument(t *testing.T) {
	const base = `{"a":{"b":1},"k":3}`
	if got, want := merged(t, base, replace("/", `[1]`)), `[1]`; got != want {
		t.Errorf("a replace at /: got %s, want %s", got, want)
	}
	if got, want := merged(t, base, patch("/", `{"k":null,"n":4}`)), `{"a":{"b":1},"n":4}`; got != want {
		t.Errorf("a patch at /: got %s, want %s", got, want)
	}
	var unset string
	for _, w := range []write{replace(unset, `[1]`), patch(unset, `{"k":null}`)} {
		if out, err := apply(base, w); !errors.Is(err, ErrPath) {
			t.Errorf("%v: %s, %v; want ErrPath", w, out, err)
		}
	}
	if out, err := Replace([]byte(base), unset, []byte(`1`)); !errors.Is(err, ErrPath) {
		t.Errorf("Replace at the empty string: %s, %v", out, err)
	}
}

// TestNamesNoPathCanSpell：名字是空的、或者带着 "/" 或 "~" 的成员没有路径。
// 它们还是文档的成员：没有写入碰它们时原样留着，补丁按名字找得到它们，
// 它们下面的成员也只有补丁写得到。
func TestNamesNoPathCanSpell(t *testing.T) {
	const base = `{"":{"x":1},"a/b":{"x":1},"m~n":{"x":1},"k":0}`
	if got, want := merged(t, base, replace("/k", `9`)), `{"":{"x":1},"a/b":{"x":1},"m~n":{"x":1},"k":9}`; got != want {
		t.Errorf("left as they are: got %s, want %s", got, want)
	}
	if got, want := merged(t, base, patch("/", `{"":{"x":2},"a/b":{"y":2},"m~n":null}`)), `{"":{"x":2},"a/b":{"x":1,"y":2},"k":0}`; got != want {
		t.Errorf("found by a patch: got %s, want %s", got, want)
	}
	// 一个 JSON Pointer 的写法在这里不是另一个名字，而是一个错误。
	for _, path := range []string{"/a~1b", "/m~0n", "/a~1b/x", "//x", "/" + "/"} {
		if out, err := apply(base, replace(path, `9`)); !errors.Is(err, ErrPath) {
			t.Errorf("a replace at %q: %s, %v; want ErrPath", path, out, err)
		}
	}
}
