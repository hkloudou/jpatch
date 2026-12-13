package compare

import (
	"fmt"
	"strings"
	"testing"

	jsonpatch "github.com/evanphx/json-patch/v5"
	"github.com/hkloudou/jpatch"
	"github.com/tidwall/sjson"
)

// members 是 large 这份文档的成员数。
const members = 13_000

// large 是一份 1 MB 的文档：一个有 13,000 个成员的对象，每个成员是一个小对象。
func large() []byte {
	var doc strings.Builder
	doc.WriteByte('{')
	for i := 0; i < members; i++ {
		if i > 0 {
			doc.WriteByte(',')
		}
		fmt.Fprintf(&doc, `"key%05d":{"id":%d,"name":"user-%d","tags":["a","b"],"score":1.50,"note":"n%d"}`, i, i, i, i)
	}
	doc.WriteByte('}')
	return []byte(doc.String())
}

// small 是一份一百来字节的文档。
var small = []byte(`{"user":{"name":"Alice","age":30,"email":"alice@example.com"},"tags":["a","b"],"active":true,"score":1.50}`)

// spread 返回第 i 次写入（共 n 次）落在 large 的哪个成员上：均匀地散开。
func spread(i, n int) int { return (2*i + 1) * members / (2 * n) }

// replaces 是对 large 的 n 次字段写入：路径两种写法各一份，还有要写的值。
func replaces(n int) (pointers, dotted []string, values [][]byte) {
	for i := 0; i < n; i++ {
		k := spread(i, n)
		pointers = append(pointers, fmt.Sprintf("/key%05d/name", k))
		dotted = append(dotted, fmt.Sprintf("key%05d.name", k))
		values = append(values, []byte(fmt.Sprintf(`"renamed-%d"`, i)))
	}
	return
}

// patches 是对 large 的 n 份补丁：各改一个成员的一个字段、删它的一个字段、
// 加一个字段。
func patches(n int) (out [][]byte) {
	for i := 0; i < n; i++ {
		out = append(out, []byte(fmt.Sprintf(`{"key%05d":{"score":%d,"tags":null,"seen":true}}`, spread(i, n), i)))
	}
	return
}

func replaceWithJpatch(doc []byte, n int) []byte {
	pointers, _, values := replaces(n)
	return jpatchReplace(doc, pointers, values)
}

func jpatchReplace(doc []byte, pointers []string, values [][]byte) []byte {
	d, err := jpatch.Parse(doc)
	if err != nil {
		panic(err)
	}
	for i, pointer := range pointers {
		if err := d.Replace(pointer, values[i]); err != nil {
			panic(err)
		}
	}
	return d.Bytes()
}

func replaceWithSjson(doc []byte, n int) []byte {
	_, dotted, values := replaces(n)
	return sjsonReplace(doc, dotted, values)
}

func sjsonReplace(doc []byte, dotted []string, values [][]byte) []byte {
	var err error
	for i, path := range dotted {
		if doc, err = sjson.SetRawBytes(doc, path, values[i]); err != nil {
			panic(err)
		}
	}
	return doc
}

func patchWithJpatch(doc []byte, n int) []byte { return jpatchPatch(doc, patches(n)) }

func jpatchPatch(doc []byte, patches [][]byte) []byte {
	d, err := jpatch.Parse(doc)
	if err != nil {
		panic(err)
	}
	for _, patch := range patches {
		if err := d.MergePatch("/", patch); err != nil {
			panic(err)
		}
	}
	return d.Bytes()
}

func patchWithJSONPatch(doc []byte, n int) []byte { return jsonpatchPatch(doc, patches(n)) }

func jsonpatchPatch(doc []byte, patches [][]byte) []byte {
	var err error
	for _, patch := range patches {
		if doc, err = jsonpatch.MergePatch(doc, patch); err != nil {
			panic(err)
		}
	}
	return doc
}

// BenchmarkReplace：对 1 MB 的文档做 1 次和 50 次字段写入，对小文档做 1 次。
func BenchmarkReplace(b *testing.B) {
	doc := large()
	for _, n := range []int{1, 50} {
		pointers, dotted, values := replaces(n)
		b.Run(fmt.Sprintf("1MB/%d/jpatch", n), func(b *testing.B) {
			b.SetBytes(int64(len(doc)))
			for i := 0; i < b.N; i++ {
				jpatchReplace(doc, pointers, values)
			}
		})
		b.Run(fmt.Sprintf("1MB/%d/sjson", n), func(b *testing.B) {
			b.SetBytes(int64(len(doc)))
			for i := 0; i < b.N; i++ {
				sjsonReplace(doc, dotted, values)
			}
		})
	}
	pointers, dotted, values := []string{"/user/name"}, []string{"user.name"}, [][]byte{[]byte(`"Bob"`)}
	b.Run("small/1/jpatch", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			jpatchReplace(small, pointers, values)
		}
	})
	b.Run("small/1/sjson", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			sjsonReplace(small, dotted, values)
		}
	})
}

// BenchmarkMergePatch：对 1 MB 的文档应用 1 份和 50 份补丁，对小文档应用 1 份。
func BenchmarkMergePatch(b *testing.B) {
	doc := large()
	for _, n := range []int{1, 50} {
		patches := patches(n)
		b.Run(fmt.Sprintf("1MB/%d/jpatch", n), func(b *testing.B) {
			b.SetBytes(int64(len(doc)))
			for i := 0; i < b.N; i++ {
				jpatchPatch(doc, patches)
			}
		})
		b.Run(fmt.Sprintf("1MB/%d/json-patch", n), func(b *testing.B) {
			b.SetBytes(int64(len(doc)))
			for i := 0; i < b.N; i++ {
				jsonpatchPatch(doc, patches)
			}
		})
	}
	patches := [][]byte{[]byte(`{"user":{"age":null,"city":"NYC"},"active":false}`)}
	b.Run("small/1/jpatch", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			jpatchPatch(small, patches)
		}
	})
	b.Run("small/1/json-patch", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			jsonpatchPatch(small, patches)
		}
	})
}
