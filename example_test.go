package jpatch_test

import (
	"errors"
	"fmt"

	"github.com/hkloudou/jpatch"
)

// 一份文档上的几次写入：文档只读一遍。
func Example() {
	doc, err := jpatch.Parse([]byte(`{"user":{"name":"Alice","age":30},"tags":["a","b"]}`))
	if err != nil {
		panic(err)
	}
	// Replace：把一个值放到一个路径上。
	if err := doc.Replace("/user/name", []byte(`"Bob"`)); err != nil {
		panic(err)
	}
	// MergePatch：把一份 RFC 7396 的补丁合并进一个路径上的值。null 表示删除。
	if err := doc.MergePatch("/user", []byte(`{"age":null,"city":"NYC"}`)); err != nil {
		panic(err)
	}
	fmt.Println(doc)
	// Output: {"user":{"name":"Bob","city":"NYC"},"tags":["a","b"]}
}

// RFC 7396 第 3 节的例子。
func ExampleMergePatch() {
	doc := []byte(`{
  "title": "Goodbye!",
  "author": {"givenName": "John", "familyName": "Doe"},
  "tags": ["example", "sample"],
  "content": "This will be unchanged"
}`)
	patch := []byte(`{
  "title": "Hello!",
  "phoneNumber": "+01-123-456-7890",
  "author": {"familyName": null},
  "tags": ["example"]
}`)
	out, err := jpatch.MergePatch(doc, patch)
	if err != nil {
		panic(err)
	}
	fmt.Println(string(out))
	// Output: {"title":"Hello!","author":{"givenName":"John"},"tags":["example"],"content":"This will be unchanged","phoneNumber":"+01-123-456-7890"}
}

// 没有写入碰过的部分，出来时和进去时逐字节相同：这里的大数、小数末尾的零
// 和成员的顺序，解码成 Go 值再编码回来都保不住。
func ExampleReplace() {
	doc := []byte(`{"id":12345678901234567890,"price":1.50,"b":1,"a":2}`)
	out, err := jpatch.Replace(doc, "/a", []byte(`{"x":null}`))
	if err != nil {
		panic(err)
	}
	fmt.Println(string(out))
	// Output: {"id":12345678901234567890,"price":1.50,"b":1,"a":{"x":null}}
}

// 路上不是对象的，都变成对象；路径上没有的成员加在最后。
func ExampleDocument_Replace() {
	var doc jpatch.Document // 一份还不存在的文档
	_ = doc.Replace("/a/b/c", []byte(`1`))
	fmt.Println(&doc)
	_ = doc.Replace("/a/b", []byte(`[1,2]`))
	_ = doc.Replace("/a/b/c", []byte(`1`)) // 数组挡在路上，和别的值一样
	fmt.Println(&doc)
	// Output:
	// {"a":{"b":{"c":1}}}
	// {"a":{"b":{"c":1}}}
}

// 在一个路径上打补丁，就是以那里的值为目标执行 RFC 7396。
func ExampleDocument_MergePatch() {
	doc, _ := jpatch.Parse([]byte(`{"settings":{"theme":"dark","font":{"size":12}}}`))
	_ = doc.MergePatch("/settings", []byte(`{"font":{"size":14,"family":"mono"},"theme":null}`))
	fmt.Println(doc)
	// Output: {"settings":{"font":{"size":14,"family":"mono"}}}
}

// 错误说明是哪里不对；失败的写入不改动文档。
func ExampleDocument_errors() {
	_, err := jpatch.Parse([]byte(`{"a":1,}`))
	fmt.Println(errors.Is(err, jpatch.ErrDocument), err)

	doc, _ := jpatch.Parse([]byte(`{"a":1}`))
	err = doc.Replace("/b", []byte(`{"c":tru}`))
	fmt.Println(errors.Is(err, jpatch.ErrValue), err)
	err = doc.Replace("b", []byte(`2`))
	fmt.Println(errors.Is(err, jpatch.ErrPath), err)
	fmt.Println(doc)
	// Output:
	// true jpatch: the document is not valid JSON: unexpected '}' at offset 7
	// true jpatch: the value is not valid JSON: unexpected '}' at offset 8
	// true jpatch: the path is not a JSON Pointer: "b" does not begin with "/"
	// {"a":1}
}

// 名字里有 "/" 或 "~" 时，用 Pointer 来拼路径。
func ExamplePointer() {
	path := jpatch.Pointer("files", "src/main.go", "~draft")
	fmt.Println(path)

	doc, _ := jpatch.Parse([]byte(`{}`))
	_ = doc.Replace(path, []byte(`true`))
	fmt.Println(doc)
	// Output:
	// /files/src~1main.go/~0draft
	// {"files":{"src/main.go":{"~draft":true}}}
}
