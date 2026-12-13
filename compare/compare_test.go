// Package compare 把 jpatch 和它当初替换掉的三个库放在一起比：
// github.com/evanphx/json-patch/v5 的 MergePatch，以及 github.com/tidwall/sjson
// 的 SetRawBytes（它用 github.com/tidwall/gjson 找位置）。
//
// 它是一个单独的模块，这样这三个库就不会成为 jpatch 的依赖。这里的测试把
// 行为上的每一处不同都钉住——README 里的对照表说的就是这些——基准测试则在
// 同一份文档、同样的写入上量出各自的耗时：
//
//	cd compare && go test ./... && go test -bench . -benchmem
package compare

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	jsonpatch "github.com/evanphx/json-patch/v5"
	"github.com/hkloudou/jpatch"
	"github.com/tidwall/sjson"
)

// outcome 是一次调用的结果，写成文本：得到的文档，或者 "error"。
func outcome(out []byte, err error) string {
	if err != nil {
		return "error"
	}
	return string(out)
}

// TestMergePatch_RFC7396AppendixA：RFC 附录 A 的十五个用例，两个库都通过。
func TestMergePatch_RFC7396AppendixA(t *testing.T) {
	for i, tt := range []struct{ original, patch, result string }{
		{`{"a":"b"}`, `{"a":"c"}`, `{"a":"c"}`},
		{`{"a":"b"}`, `{"b":"c"}`, `{"a":"b","b":"c"}`},
		{`{"a":"b"}`, `{"a":null}`, `{}`},
		{`{"a":"b","b":"c"}`, `{"a":null}`, `{"b":"c"}`},
		{`{"a":["b"]}`, `{"a":"c"}`, `{"a":"c"}`},
		{`{"a":"c"}`, `{"a":["b"]}`, `{"a":["b"]}`},
		{`{"a":{"b":"c"}}`, `{"a":{"b":"d","c":null}}`, `{"a":{"b":"d"}}`},
		{`{"a":[{"b":"c"}]}`, `{"a":[1]}`, `{"a":[1]}`},
		{`["a","b"]`, `["c","d"]`, `["c","d"]`},
		{`{"a":"b"}`, `["c"]`, `["c"]`},
		{`{"a":"foo"}`, `null`, `null`},
		{`{"a":"foo"}`, `"bar"`, `"bar"`},
		{`{"e":null}`, `{"a":1}`, `{"e":null,"a":1}`},
		{`[1,2]`, `{"a":"b","c":null}`, `{"a":"b"}`},
		{`{}`, `{"a":{"bb":{"ccc":null}}}`, `{"a":{"bb":{}}}`},
	} {
		if got := outcome(jpatch.MergePatch([]byte(tt.original), []byte(tt.patch))); got != tt.result {
			t.Errorf("case %d, jpatch: %s", i+1, got)
		}
		if got := outcome(jsonpatch.MergePatch([]byte(tt.original), []byte(tt.patch))); got != tt.result {
			t.Errorf("case %d, json-patch: %s", i+1, got)
		}
	}
}

// TestMergePatch_WhereTheyDiffer：附录 A 之外，jpatch 和 json-patch 不同的
// 每一处。每一行里 jpatch 的结果都是 RFC 7396 第 2 节的函数给出的那个。
func TestMergePatch_WhereTheyDiffer(t *testing.T) {
	for _, tt := range []struct{ what, doc, patch, jpatch, jsonpatch string }{
		// RFC：不是对象的补丁“总是用整个补丁替换整个目标”，而数组不是对象。
		// json-patch 进到数组里面，把其中对象的 null 成员去掉。
		{"a null inside an array of the patch", `{}`, `{"a":[{"b":null,"c":1}]}`,
			`{"a":[{"b":null,"c":1}]}`, `{"a":[{"c":1}]}`},
		{"a patch that is an array", `{"a":1}`, `[{"b":null}]`,
			`[{"b":null}]`, `[{}]`},

		// RFC："if Target is not an Object: Target = {}"。null 也不是对象，
		// json-patch 却拒绝它；没有文档也一样。
		{"a target that is null", `null`, `{"a":1}`,
			`{"a":1}`, `error`},
		{"no target at all", ``, `{"a":1}`,
			`{"a":1}`, `error`},

		// 没有写入碰过的成员：json-patch 把每个值重新编码，于是 "<"、">"、
		// "&" 变成转义，值里面的空白没了。jpatch 一个字节都不动。
		{"a string with <, > and & that the patch does not name", `{"h":"<a&b>"}`, `{"x":1}`,
			`{"h":"<a&b>","x":1}`, `{"h":"` + "\\" + `u003ca` + "\\" + `u0026b` + "\\" + `u003e","x":1}`},
		{"the space inside a value that the patch does not name", `{"k":[ 1 , 2 ]}`, `{"x":1}`,
			`{"k":[ 1 , 2 ],"x":1}`, `{"k":[1,2],"x":1}`},

		// 同一个名字出现两次，RFC 说结果没有定义。jpatch：目标里以后一个为准，
		// 补丁里一个接一个地应用。json-patch：目标里的写出来还是两个（值都是
		// 后一个的），补丁里只有后一个算数。
		{"one name twice in the target", `{"a":1,"a":2}`, `{"b":1}`,
			`{"a":2,"b":1}`, `{"a":2,"a":2,"b":1}`},
		{"one name twice in the patch", `{"a":{"x":1}}`, `{"a":{"y":2},"a":{"z":3}}`,
			`{"a":{"x":1,"y":2,"z":3}}`, `{"a":{"x":1,"z":3}}`},
	} {
		if got := outcome(jpatch.MergePatch([]byte(tt.doc), []byte(tt.patch))); got != tt.jpatch {
			t.Errorf("%s, jpatch: got %s, want %s", tt.what, got, tt.jpatch)
		}
		if got := outcome(jsonpatch.MergePatch([]byte(tt.doc), []byte(tt.patch))); got != tt.jsonpatch {
			t.Errorf("%s, json-patch: got %s, want %s", tt.what, got, tt.jsonpatch)
		}
	}
}

// TestMergePatch_NewMembersComeInThePatchsOrder：已有的成员，两个库都留在
// 原位。补丁新加的成员，jpatch 按它们在补丁里的先后排在最后；json-patch
// 把补丁读进一个 Go map 再遍历，所以新成员的先后每次运行都可能不一样——
// 同一份文档、同一份补丁，写出来的文本不是同一个。
func TestMergePatch_NewMembersComeInThePatchsOrder(t *testing.T) {
	doc, patch := []byte(`{"z":1,"a":2,"m":3}`), []byte(`{"q":1,"b":2,"y":3,"c":4,"a":9}`)
	const kept = `{"z":1,"a":9,"m":3,`
	texts := map[string]bool{}
	for i := 0; i < 300; i++ {
		if got := outcome(jpatch.MergePatch(doc, patch)); got != kept+`"q":1,"b":2,"y":3,"c":4}` {
			t.Fatalf("jpatch: %s", got)
		}
		got := outcome(jsonpatch.MergePatch(doc, patch))
		if !strings.HasPrefix(got, kept) || !sameValue(got, kept+`"q":1,"b":2,"y":3,"c":4}`) {
			t.Fatalf("json-patch: %s", got)
		}
		texts[got] = true
	}
	if len(texts) < 2 {
		t.Errorf("json-patch wrote the new members in one order 300 times over: %v", texts)
	}
}

// sameValue 报告 a 和 b 是否是同一个 JSON 值，成员的顺序不限。
func sameValue(a, b string) bool {
	var x, y any
	return json.Unmarshal([]byte(a), &x) == nil && json.Unmarshal([]byte(b), &y) == nil && reflect.DeepEqual(x, y)
}

// TestMergePatch_WhereTheyAgree：数字的写法和已有成员的顺序，两个库都保得住；
// 不是 JSON 的文档和补丁，两个库都拒绝。
func TestMergePatch_WhereTheyAgree(t *testing.T) {
	for _, tt := range []struct{ doc, patch, want string }{
		{`{"n":1.50,"big":12345678901234567890,"e":1e400}`, `{"x":1}`, `{"n":1.50,"big":12345678901234567890,"e":1e400,"x":1}`},
		{`{"z":1,"a":2,"m":3}`, `{"b":0,"a":9}`, `{"z":1,"a":9,"m":3,"b":0}`},
		{`5`, `{"a":1}`, `{"a":1}`},
		{`{"k":{"old":2}}`, `{"k":null,"j":{"n":null}}`, `{"j":{}}`},
		{`{"a":1}corrupt`, `{"b":1}`, `error`},
		{`[1,2,`, `{"b":1}`, `error`},
		{`{"a":1}`, `{"b":}`, `error`},
	} {
		if got := outcome(jpatch.MergePatch([]byte(tt.doc), []byte(tt.patch))); got != tt.want {
			t.Errorf("%s patched with %s, jpatch: %s", tt.doc, tt.patch, got)
		}
		if got := outcome(jsonpatch.MergePatch([]byte(tt.doc), []byte(tt.patch))); got != tt.want {
			t.Errorf("%s patched with %s, json-patch: %s", tt.doc, tt.patch, got)
		}
	}
}

// TestReplace_WhereTheyDiffer：jpatch 的 Replace 和 sjson 的 SetRawBytes 不同
// 的每一处。两者的路径写法不同：jpatch 是 JSON Pointer，sjson 用 "." 分隔。
func TestReplace_WhereTheyDiffer(t *testing.T) {
	for _, tt := range []struct{ what, doc, pointer, dotted, value, jpatch, sjson string }{
		// sjson 不检查值，也不检查文档：给它什么，它就拼进去什么，不报错。
		{"a value that is not JSON", `{"a":1}`, "/b", "b", `{broken`,
			`error`, `{"a":1,"b":{broken}`},
		{"a value that is two values", `{"a":1}`, "/b", "b", `1 2`,
			`error`, `{"a":1,"b":1 2}`},
		{"a document with something after it", `{"a":1}corrupt`, "/b", "b", `9`,
			`error`, `{"a":1,"b":9}`},
		{"a document cut short", `{"a":1`, "/b", "b", `9`,
			`error`, `,"b":9}`},
		{"a document cut short inside the field written to", `{"a":{"b":1`, "/a/c", "a.c", `9`,
			`error`, `{"a":,"c":9}`},

		// 数组。jpatch 的路径只指对象的成员，数组挡在路上就和别的值一样变成
		// 对象。sjson 的路径会数数组的项：数字是下标，不够长就用 null 补，
		// 不是数字就失败——这样的一次写入之后，这个位置就再也写不进去了。
		{"a name below an array", `{"a":[1,2]}`, "/a/b", "a.b", `1`,
			`{"a":{"b":1}}`, `error`},
		{"a name into a document that is an array", `[1,2]`, "/x", "x", `9`,
			`{"x":9}`, `error`},
		{"a number below an array", `{"a":[1,2]}`, "/a/0", "a.0", `9`,
			`{"a":{"0":9}}`, `{"a":[9,2]}`},
		{"a number past the end of an array", `{"a":[1,2]}`, "/a/5", "a.5", `9`,
			`{"a":{"5":9}}`, `{"a":[1,2,null,null,null,9]}`},
		{"a number where nothing is", `{}`, "/a/0", "a.0", `9`,
			`{"a":{"0":9}}`, `{"a":[9]}`},

		// 路径的写法。在 sjson 里 "." 是分隔符，名字里的 "." 要转义；"#" 等
		// 字符另有含义。JSON Pointer 只有 "/" 和 "~" 要转义。
		{"a name with a dot, written plainly", `{"a.b":1,"a":{"b":2}}`, "/a.b", "a.b", `9`,
			`{"a.b":9,"a":{"b":2}}`, `{"a.b":1,"a":{"b":9}}`},
		{"a name that is #", `{"a":{"b":1}}`, "/a/#", "a.#", `9`,
			`{"a":{"b":1,"#":9}}`, `{"a":{"b":1}}`},
		{"the document itself", `{"a":1}`, "", "", `9`,
			`9`, `{"a":1,"":9}`},

		// 同一个名字出现两次：sjson 写的是前一个，而读这份文档的人（包括
		// encoding/json）看到的是后一个，也就是没写进去。
		{"one name twice", `{"a":1,"a":2}`, "/a", "a", `9`,
			`{"a":9}`, `{"a":9,"a":2}`},

		// 空白。sjson 把值拼进原文，别处一个字节都不动，值两边的空白也带着。
		// jpatch 去掉值两边的空白，以及被写入的那个对象自己的空白；值里面的
		// 空白、没被写入的成员里面的空白，都留着。
		{"the space of the object written to", `{ "z" : [ 1 , 2 ] , "k":"<&>" }`, "/n", "n", `9`,
			`{"z":[ 1 , 2 ],"k":"<&>","n":9}`, `{ "z" : [ 1 , 2 ] , "k":"<&>" ,"n":9}`},
		{"the space around the value", `{"a":1}`, "/x", "x", ` [1, 2] `,
			`{"a":1,"x":[1, 2]}`, `{"a":1,"x": [1, 2] }`},
	} {
		got := outcome(jpatch.Replace([]byte(tt.doc), tt.pointer, []byte(tt.value)))
		if got != tt.jpatch {
			t.Errorf("%s, jpatch: got %s, want %s", tt.what, got, tt.jpatch)
		}
		if got != "error" && !json.Valid([]byte(got)) {
			t.Errorf("%s, jpatch: %s is not JSON", tt.what, got)
		}
		if got := outcome(sjson.SetRawBytes([]byte(tt.doc), tt.dotted, []byte(tt.value))); got != tt.sjson {
			t.Errorf("%s, sjson: got %s, want %s", tt.what, got, tt.sjson)
		}
	}
}

// TestReplace_WhereTheyAgree：路上缺的对象两个库都会建出来，挡在路上的数字、
// 字符串和 null 两个库都换成对象，没被写入的成员两个库都一个字节不动。
func TestReplace_WhereTheyAgree(t *testing.T) {
	for _, tt := range []struct{ doc, pointer, dotted, value, want string }{
		{`{"user":{"name":"Alice","age":30}}`, "/user/name", "user.name", `"Bob"`, `{"user":{"name":"Bob","age":30}}`},
		{`{"a":1}`, "/b/c/d", "b.c.d", `1`, `{"a":1,"b":{"c":{"d":1}}}`},
		{`{"a":5}`, "/a/b", "a.b", `1`, `{"a":{"b":1}}`},
		{`{"a":"s"}`, "/a/b", "a.b", `1`, `{"a":{"b":1}}`},
		{`{"a":null}`, "/a/b", "a.b", `1`, `{"a":{"b":1}}`},
		{`5`, "/x", "x", `9`, `{"x":9}`},
		{``, "/x", "x", `9`, `{"x":9}`},
		{`{"a.b":1,"a":{"b":2}}`, "/a.b", `a\.b`, `9`, `{"a.b":9,"a":{"b":2}}`},
		{`{"n":1.50,"h":"<&>","big":12345678901234567890}`, "/x", "x", `9`, `{"n":1.50,"h":"<&>","big":12345678901234567890,"x":9}`},
	} {
		if got := outcome(jpatch.Replace([]byte(tt.doc), tt.pointer, []byte(tt.value))); got != tt.want {
			t.Errorf("%s at %s, jpatch: %s", tt.doc, tt.pointer, got)
		}
		if got := outcome(sjson.SetRawBytes([]byte(tt.doc), tt.dotted, []byte(tt.value))); got != tt.want {
			t.Errorf("%s at %s, sjson: %s", tt.doc, tt.dotted, got)
		}
	}
}

// TestTheSameWritesGiveTheSameDocument：基准测试里的写入，各个库做出来的是
// 同一份文档——否则比它们的耗时没有意义。
func TestTheSameWritesGiveTheSameDocument(t *testing.T) {
	doc := large()
	if len(doc) < 1_000_000 || !json.Valid(doc) {
		t.Fatalf("the document is %d bytes", len(doc))
	}
	for _, n := range []int{1, 50} {
		j, s := replaceWithJpatch(doc, n), replaceWithSjson(doc, n)
		if !same(j, s) {
			t.Errorf("%d replaces: jpatch and sjson made different documents", n)
		}
		j, e := patchWithJpatch(doc, n), patchWithJSONPatch(doc, n)
		if !same(j, e) {
			t.Errorf("%d patches: jpatch and json-patch made different documents", n)
		}
	}
}

func same(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	x1, _ := json.Marshal(x)
	y1, _ := json.Marshal(y)
	return string(x1) == string(y1) && len(x1) > 2
}
