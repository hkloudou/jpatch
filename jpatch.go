// Package jpatch 把写入应用到一份 JSON 文档上。写入有两种：Replace 把一个
// 值放到某个路径上；MergePatch 把一份 JSON Merge Patch（RFC 7396）合并进
// 那里已有的内容。
//
//	doc, err := jpatch.Parse([]byte(`{"user":{"name":"Alice","age":30}}`))
//	err = doc.Replace("/user/name", []byte(`"Bob"`))
//	err = doc.MergePatch("/user", []byte(`{"age":null,"city":"NYC"}`))
//	doc.Bytes() // {"user":{"name":"Bob","city":"NYC"}}
//
// 文档从不被转成 Go 值，它始终是写入时的那些字节。只有写入要进入的对象才会
// 被拆开，一次拆一层，拆成它的成员。所以没有写入碰过的部分，出来时和进去时
// 逐字节相同——数字、转义、空白、成员的顺序都不变；被写入的成员留在原位，
// 新成员排在最后；而且不管要应用多少次写入，文档只读一遍。
//
// 路径以 "/" 开头："/" 是文档本身，"/user/name" 是成员 "user" 的成员
// "name"。"/" 是唯一的分隔符，名字原样使用，没有转义：所以 "/a.b" 是一个
// 名字。空串不是路径——一个忘了赋值的路径不该指着整份文档；名字是空的、
// 或者带着 "/" 或 "~" 的成员没有路径，要写它们得在所属的对象上打补丁。
//
// 路径只指对象的成员：数组和 RFC 7396 里一样是一个整体，没有“数组的第几
// 项”这种位置。路径经过的地方不是对象时——不存在、是数字、是数组，都
// 一样——那里就变成一个对象，和 RFC 7396 对待不是对象的目标一样。所以一次
// 写入只会因为它自己不对而失败，不会因为文档里已经有什么而失败。
//
// 没有返回错误时，结果一定是合法的 JSON：文档在 Parse 时检查，每次写入的
// 值在写入时检查，用的是和 encoding/json 完全相同的标准，嵌套上限也相同
// （MaxDepth）。失败的写入不改动文档。
//
// 这个包只依赖标准库。
package jpatch

import (
	"errors"
	"fmt"
)

var (
	// ErrDocument：交给 Parse 的文档不是合法的 JSON。
	ErrDocument = errors.New("jpatch: the document is not valid JSON")
	// ErrValue：一次写入的值（或补丁）不是合法的 JSON。
	ErrValue = errors.New("jpatch: the value is not valid JSON")
	// ErrPath：路径不以 "/" 开头，或者里面有空的名字，或者有 "~"。
	ErrPath = errors.New("jpatch: the path is not valid")
	// ErrTooDeep：一次写入的值放到它的路径之下，嵌套会超过 MaxDepth 层。
	// 值是从头往后检查的，先遇到哪样不对就报哪样：嵌套先超了，就是这个
	// 错误，哪怕它后面还写坏了；路径本身比 MaxDepth 还长时也是，值不用看。
	ErrTooDeep = errors.New("jpatch: the value is nested too deep to stand at its path")
)

// Document 是一份正在被写入的 JSON 文档。零值是一份还不存在的文档，可以
// 直接往里写。它不能同时在多个 goroutine 里使用，也不要复制它：副本和原件
// 会共用同一批成员。
type Document struct {
	root node
	text text // 交给 Parse 的那份文档
}

// Parse 检查 doc 是合法的 JSON，并返回可以往里写的 Document。空的 doc
// （没有内容，或只有空白）是一份还不存在的文档，和 null 一样对待。
//
// Document 留着 doc，也留着之后写进来的每个值，都不复制：在用完这个
// Document 之前，不要改动它们。
func Parse(doc []byte) (*Document, error) {
	d := &Document{}
	if skipSpace(doc, 0) == len(doc) {
		return d, nil
	}
	d.text.data = doc
	root, err := d.text.check(MaxDepth)
	if err == errDeep {
		return nil, fmt.Errorf("%w: it is nested more than %d levels deep", ErrDocument, MaxDepth)
	} else if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrDocument, err)
	}
	d.root = root
	return d, nil
}

// Replace 把 value 放到 path 上，不管那里原来有什么。value 整个放进去，
// 里面的 null 也是：在这里 null 和其他任何值一样是一个值，path 上的成员
// 变成 null，而不是消失。path 上没有成员时，它被加在所属对象的最后，路上
// 缺的对象也一并建出来。
func (d *Document) Replace(path string, value []byte) error {
	target, v, err := d.at(path, value)
	if err != nil {
		return err
	}
	*target = v
	return nil
}

// MergePatch 以 path 上的值为目标，执行 RFC 7396 的 MergePatch。path 为
// "/" 时，它就是 RFC 的函数本身；path 上没有成员、或者不是对象时，目标就是
// RFC 里那个 “is not an Object” 的目标。
//
// 表示删除的是补丁里成员的值 null。补丁本身是 null 时，它和任何不是对象的
// 补丁一样，整个替换目标：path 上的成员变成 null，而不是消失。要删除 path
// 上的成员，在它所属的对象上打补丁：MergePatch("/a", `{"b":null}`)。
//
// 补丁要一个接一个地应用：两份补丁不能先合成一份再应用，因为前一份里表示
// 删除的 null，到了后一份面前只是一个会被换掉的值。
func (d *Document) MergePatch(path string, patch []byte) error {
	target, p, err := d.at(path, patch)
	if err != nil {
		return err
	}
	target.patch(p.in, p.start)
	return nil
}

// at 检查一次写入的路径和值，然后返回路径所指的那个位置——路上不是对象的
// 都换成对象——以及检查过的值。文档在所有检查都通过之后才被改动。
func (d *Document) at(path string, value []byte) (*node, node, error) {
	var short [8]string
	names, err := split(short[:0], path)
	if err != nil {
		return nil, node{}, err
	}
	// 值最终的深度不会超过它的路径加上它自身的深度，补丁也一样：补丁的成员
	// 落在目标的成员所在的位置。所以留给它的层数是 MaxDepth 减去路径的长度；
	// 不这样量，合并出来的文档会深到标准库的解码器读不了。
	var v node
	room := MaxDepth - len(names)
	if room < 0 {
		err = errDeep // 光是路径就已经太深了，值是什么都一样
	} else {
		v, err = (&text{data: value}).check(room)
	}
	if err == errDeep {
		return nil, node{}, fmt.Errorf("%w: under %d names it would go more than %d levels deep", ErrTooDeep, len(names), MaxDepth)
	} else if err != nil {
		return nil, node{}, fmt.Errorf("%w: %v", ErrValue, err)
	}
	target := &d.root
	var buf [64]byte
	for _, name := range names {
		target = target.open().member(nil, append(buf[:0], name...))
	}
	return target, v, nil
}

// Bytes 返回文档现在的样子。返回的切片是新分配的，归调用方所有：它不与
// doc 共享内存，也不与任何一次写入的值共享。
func (d *Document) Bytes() []byte {
	return d.root.appendTo(make([]byte, 0, d.root.size()))
}

// String 以字符串返回文档现在的样子。
func (d *Document) String() string { return string(d.Bytes()) }

// Replace 把 value 放到 doc 的 path 上，返回得到的文档。要应用不止一次
// 写入时，用 Parse：它只读文档一遍。
func Replace(doc []byte, path string, value []byte) ([]byte, error) {
	d, err := Parse(doc)
	if err != nil {
		return nil, err
	}
	if err := d.Replace(path, value); err != nil {
		return nil, err
	}
	return d.Bytes(), nil
}

// MergePatch 把 patch 这份 JSON Merge Patch（RFC 7396）应用到 doc 上，
// 返回得到的文档。要在某个路径上应用，或者要应用不止一次写入时，用 Parse。
func MergePatch(doc, patch []byte) ([]byte, error) {
	d, err := Parse(doc)
	if err != nil {
		return nil, err
	}
	if err := d.MergePatch("/", patch); err != nil {
		return nil, err
	}
	return d.Bytes(), nil
}
