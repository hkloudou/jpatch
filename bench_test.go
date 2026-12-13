package jpatch

import (
	"fmt"
	"strings"
	"testing"
)

// benchMembers 是 benchDoc 这份文档的成员数。
const benchMembers = 13_000

// benchDoc 是一份 1 MB 的文档：一个有 13,000 个成员的对象，每个成员是一个
// 小对象。compare 模块里拿来和别的库比的是同一份。
func benchDoc() []byte {
	var doc strings.Builder
	doc.WriteByte('{')
	for i := 0; i < benchMembers; i++ {
		if i > 0 {
			doc.WriteByte(',')
		}
		fmt.Fprintf(&doc, `"key%05d":{"id":%d,"name":"user-%d","tags":["a","b"],"score":1.50,"note":"n%d"}`, i, i, i, i)
	}
	doc.WriteByte('}')
	return []byte(doc.String())
}

// benchWrites 是对 benchDoc 的 n 次写入，均匀地散在它的成员上：merge 为假时
// 是字段写入，为真时是补丁。
func benchWrites(n int, merge bool) (writes []write) {
	for i := 0; i < n; i++ {
		k := (2*i + 1) * benchMembers / (2 * n)
		if merge {
			writes = append(writes, patch("/", fmt.Sprintf(`{"key%05d":{"score":%d,"tags":null,"seen":true}}`, k, i)))
		} else {
			writes = append(writes, replace(fmt.Sprintf("/key%05d/name", k), fmt.Sprintf(`"renamed-%d"`, i)))
		}
	}
	return writes
}

func benchmark(b *testing.B, doc []byte, writes []write) {
	bodies := make([][]byte, len(writes))
	for i, w := range writes {
		bodies[i] = []byte(w.body)
	}
	b.SetBytes(int64(len(doc)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		d, err := Parse(doc)
		if err != nil {
			b.Fatal(err)
		}
		for j, w := range writes {
			if w.merge {
				err = d.MergePatch(w.path, bodies[j])
			} else {
				err = d.Replace(w.path, bodies[j])
			}
			if err != nil {
				b.Fatal(err)
			}
		}
		if len(writes) > 0 {
			d.Bytes()
		}
	}
}

// BenchmarkParse：只检查 1 MB 的文档，不写入。
func BenchmarkParse(b *testing.B) { benchmark(b, benchDoc(), nil) }

// BenchmarkReplace：读 1 MB 的文档，做 n 次字段写入，写出结果。
func BenchmarkReplace(b *testing.B) {
	doc := benchDoc()
	for _, n := range []int{1, 50} {
		b.Run(fmt.Sprint(n), func(b *testing.B) { benchmark(b, doc, benchWrites(n, false)) })
	}
}

// BenchmarkMergePatch：读 1 MB 的文档，应用 n 份补丁，写出结果。
func BenchmarkMergePatch(b *testing.B) {
	doc := benchDoc()
	for _, n := range []int{1, 50} {
		b.Run(fmt.Sprint(n), func(b *testing.B) { benchmark(b, doc, benchWrites(n, true)) })
	}
}

// BenchmarkSmall：一百来字节的文档上的一次写入。
func BenchmarkSmall(b *testing.B) {
	doc := []byte(`{"user":{"name":"Alice","age":30,"email":"alice@example.com"},"tags":["a","b"],"active":true,"score":1.50}`)
	b.Run("Replace", func(b *testing.B) { benchmark(b, doc, []write{replace("/user/name", `"Bob"`)}) })
	b.Run("MergePatch", func(b *testing.B) {
		benchmark(b, doc, []write{patch("/", `{"user":{"age":null,"city":"NYC"},"active":false}`)})
	})
}
