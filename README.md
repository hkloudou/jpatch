# jpatch

[![最新版本](https://img.shields.io/github/v/release/hkloudou/jpatch?sort=semver&logo=github&color=2563eb)](https://github.com/hkloudou/jpatch/releases/latest)
[![Go 版本](https://img.shields.io/github/go-mod/go-version/hkloudou/jpatch?logo=go&logoColor=white&color=007D9C&label=Go)](https://github.com/hkloudou/jpatch/blob/main/go.mod)
[![无外部依赖](https://img.shields.io/badge/dependencies-0-238636)](https://pkg.go.dev/github.com/hkloudou/jpatch?tab=imports)
[![CI](https://github.com/hkloudou/jpatch/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/hkloudou/jpatch/actions/workflows/ci.yml)
[![开放问题](https://img.shields.io/github/issues/hkloudou/jpatch?color=238636)](https://github.com/hkloudou/jpatch/issues)

`github.com/hkloudou/jpatch` 把写入应用到一份 JSON 文档上。写入有两种：

- **Replace**：把一个值放到某个路径上。
- **MergePatch**：把一份 JSON Merge Patch（[RFC 7396](https://www.rfc-editor.org/rfc/rfc7396)）合并进某个路径上已有的内容。

文档从不被转成 Go 值，它始终是写入时的那些字节。只依赖 Go 标准库。

## 安装

```bash
go get github.com/hkloudou/jpatch
```

需要 Go 1.21 或更新的版本。

## 用法

```go
import "github.com/hkloudou/jpatch"

doc, err := jpatch.Parse([]byte(`{"user":{"name":"Alice","age":30},"tags":["a","b"]}`))
if err != nil { /* 文档不是合法的 JSON */ }

err = doc.Replace("/user/name", []byte(`"Bob"`))
err = doc.MergePatch("/user", []byte(`{"age":null,"city":"NYC"}`)) // null 表示删除

doc.Bytes() // {"user":{"name":"Bob","city":"NYC"},"tags":["a","b"]}
```

只做一次写入时，不必先 `Parse`：

```go
out, err := jpatch.Replace(doc, "/user/name", []byte(`"Bob"`))
out, err := jpatch.MergePatch(doc, patch) // 就是 RFC 7396 的 MergePatch(doc, patch)
```

## 它保证什么

**没有写入碰过的部分，出来时和进去时逐字节相同。** 只有写入要进入的对象才会被拆开，一次拆一层，拆成它的成员；别的一律原样抄过去。所以数字的写法（`1.50`、`1e3`、`12345678901234567890`）、字符串的转义（`"\u00e9"`、`"a\/b"`、`"<&>"`）、值里面的空白、成员的顺序、成员名字的写法，都不变。被写入的成员留在原位，新成员排在所属对象的最后。被拆开的对象自己的空白（成员之间的、冒号两边的）不保留。

**没有返回错误时，结果一定是合法的 JSON。** 文档在 `Parse` 时整个检查，每次写入的值在写入时检查，用的是和 `encoding/json` 完全相同的标准（模糊测试拿两者互相核对），嵌套上限也相同（`MaxDepth`，10000 层）：一个放到它的路径之下会让文档超过这个深度的值会被拒绝，这样合并出来的文档标准库一定读得了。

**一次写入只会因为它自己不对而失败。** 路径不是 JSON Pointer（`ErrPath`）、值不是 JSON（`ErrValue`）、值在它的路径之下嵌套太深（`ErrTooDeep`）——只有这三种。值是从头往后检查的，先遇到哪样不对就报哪样：一个嵌套先超了限、后面又写坏了的值，报的是 `ErrTooDeep`。文档里已经有什么，不会让写入失败：路径经过的地方不是对象时（不存在、是数字、是数组，都一样），那里就变成一个对象，和 RFC 7396 对待不是对象的目标一样。失败的写入不改动文档。

**不管应用多少次写入，文档只读一遍。** 而且读的代价与文档的大小成正比，与嵌套多深无关：一份嵌套一万层的文档，一层一层打开到底，也只是读一遍。写入的代价同样只跟写入自己的大小有关：同一个名字设置又删除多少次、对象里别的名字有多长，都不让它变慢。

## 两种写入

### Replace

`Replace(path, value)` 把 `value` 整个放到 `path` 上，不管那里原来有什么。`value` 里的 `null` 也原样放进去；`value` 本身是 `null` 时，那个成员的值变成 `null`，而不是消失。`path` 上没有成员时，它被加在所属对象的最后，路上缺的对象也一并建出来。

### MergePatch

`MergePatch(path, patch)` 以 `path` 上的值为目标，执行 RFC 7396 第 2 节的函数，逐行对应：

- 补丁是对象时，它的成员一个个合并进目标：值为 `null` 的成员从目标里删除，其他成员递归合并。目标不是对象（或者不存在）时，先当它是 `{}`。
- 补丁不是对象时，它整个替换目标。数组不是对象：数组总是整个替换，数组里面的 `null` 是值，原样保留。

表示删除的是补丁里成员的值 `null`。补丁本身是 `null` 时，它和任何不是对象的补丁一样整个替换目标：`MergePatch("/a/b", null)` 让成员 `b` 变成 `null`，而不是消失；要删除它，在它所属的对象上打补丁，`MergePatch("/a", {"b":null})`。

`path` 为 `""` 时就是 RFC 的函数本身。测试以 RFC 为准：附录 A 的十五个用例逐行照搬，第 3 节的例子，第 2 节的函数逐个分支，再加上随机文档上的随机写入，结果与这个函数最直白的写法（作用在解码后的 Go 值上）相比较。

补丁要一个接一个地应用。两份补丁不能先合成一份再应用：前一份里表示删除的 `null`，到了后一份面前只是一个会被换掉的值，那次删除就丢了。

### 路径

路径是 JSON Pointer（[RFC 6901](https://www.rfc-editor.org/rfc/rfc6901)）：

| 路径 | 指的是 |
| --- | --- |
| `""` | 文档本身 |
| `"/user/name"` | 成员 `user` 的成员 `name` |
| `"/a.b"` | 名为 `a.b` 的成员：`/` 是唯一的分隔符 |
| `"/a~1b"` | 名为 `a/b` 的成员：名字里的 `/` 写成 `~1`，`~` 写成 `~0` |
| `"/"` | 名字是空串的那个成员 |

`jpatch.Pointer("files", "src/main.go")` 替你做转义，得到 `/files/src~1main.go`。

路径只指对象的成员。数组和在 RFC 7396 里一样是一个整体，没有“数组的第几项”这种位置：`/list/0` 是 `list` 下面名为 `0` 的成员，而 `list` 如果是数组，它会像任何挡在路上的值一样变成对象。

### 同名的成员

RFC 说，有同名成员的对象，合并的结果没有定义。在这里：文档里同名的两个成员，后一个才是实际存在的成员（和 `encoding/json` 读它时一样），对象被拆开时前一个被去掉；补丁里同名的两个成员，一个接一个地应用。

名字是按它读出来的字符比较的，所以 `"caf\u00e9"` 和 `"café"` 是同一个成员；找到之后，名字保持文档里原来的写法。

## 和别的库比

[lake](https://github.com/hkloudou/lake) 原来用三个库做这件事：[gjson](https://github.com/tidwall/gjson) 找字段，[sjson](https://github.com/tidwall/sjson) 把字段放回去，[json-patch](https://github.com/evanphx/json-patch) 应用 RFC 7396 的补丁。jpatch 是从 lake 里替换掉它们的那个包独立出来的。

[`compare/`](compare) 是一个单独的模块（这样这三个库不会成为 jpatch 的依赖），它把下面说的每一处行为不同都写成了测试，并在同一份文档、同样的写入上量出各自的耗时。

### MergePatch：对比 json-patch v5

RFC 附录 A 的十五个用例两边都通过。不同的地方：

| | jpatch | json-patch v5 |
| --- | --- | --- |
| 补丁里数组中的对象带 `null` 成员：`{"a":[{"b":null,"c":1}]}` | 数组整个保留（RFC：数组不是对象，整个替换） | 进到数组里把 `null` 成员去掉：`{"a":[{"c":1}]}` |
| 目标是 `null`，或者没有目标 | 当作 `{}`（RFC："if Target is not an Object"） | 报错 |
| 补丁没提到的字符串里有 `<`、`>`、`&` | 一个字节不动 | 重新编码成 `\u003c` 等转义 |
| 补丁没提到的值里面的空白 | 一个字节不动 | 去掉 |
| 目标里同一个名字出现两次 | 以后一个为准，前一个去掉 | 写出来还是两个，值都是后一个的 |
| 补丁里同一个名字出现两次 | 一个接一个地应用 | 只有后一个算数 |
| 补丁新加的几个成员的先后 | 按它们在补丁里的先后 | 每次运行都可能不一样（它遍历一个 Go map）：同样的输入，写出来的文本不是同一个 |
| 数字的写法、已有成员的顺序 | 保留 | 保留 |
| 文档或补丁不是 JSON | 报错，说明在哪个位置 | 报错 |

### Replace：对比 sjson

| | jpatch | sjson |
| --- | --- | --- |
| 值不是 JSON | 报错 | 原样拼进去，不报错：文档从此不是 JSON |
| 文档不是 JSON（被截断、后面有多余内容） | 报错 | 不报错，拼出一段坏文本 |
| 数组挡在路上：对 `{"a":[1,2]}` 写 `a` 下面的 `b` | 数组变成对象：`{"a":{"b":1}}` | 报错——这个位置从此写不进去 |
| 路径里的数字：对 `{"a":[1,2]}` 写 `a` 下面的 `5` | 是名字：`{"a":{"5":9}}` | 是下标，不够长用 `null` 补：`{"a":[1,2,null,null,null,9]}` |
| 路径的写法 | JSON Pointer，只有 `/` 和 `~` 要转义 | `.` 分隔，名字里的 `.` 要转义，`#`、`*`、`?` 等另有含义 |
| 同一个名字出现两次 | 写的是实际存在的那一个（后一个） | 写的是前一个，读的人看到的还是后一个的旧值 |
| 被写入的对象自己的空白 | 去掉 | 保留（它把值拼进原文，别处不动） |
| 数字、字符串的写法，成员的顺序 | 保留 | 保留 |

### 耗时

一份 1 MB 的文档（一个对象，13,000 个成员，每个成员是一个小对象），写入均匀地散在它的成员上；另有一份一百来字节的小文档。Apple M4，Go 1.26，`cd compare && go test -bench . -benchmem`：

| 1 MB 的文档 | jpatch | sjson | json-patch v5 | lake 原来的 `internal/merge` |
| --- | --- | --- | --- | --- |
| 1 次字段写入 | 1.60 ms，9 次分配 | **0.30 ms**，4 次分配 | — | 7.80 ms，130,193 次分配 |
| 50 次字段写入 | **1.63 ms**，156 次分配 | 15.0 ms，202 次分配 | — | 7.99 ms |
| 1 份补丁 | **1.60 ms**，10 次分配 | — | 11.3 ms，130,224 次分配 | 7.86 ms |
| 50 份补丁 | **1.66 ms**，206 次分配 | — | 564 ms，6,511,126 次分配 | 8.05 ms |

| 小文档 | jpatch | sjson | json-patch v5 |
| --- | --- | --- | --- |
| 1 次字段写入 | 569 ns，7 次分配 | **172 ns**，7 次分配 | — |
| 1 份补丁 | **708 ns**，8 次分配 | — | 4,592 ns，121 次分配 |

（sjson 没有合并补丁，json-patch 的 RFC 6902 `replace` 不会建出路上缺的对象，所以各比各的那一种。）

jpatch 的代价是把文档读一遍，其中多半是检查它是不是合法的 JSON（比 `encoding/json` 的 `Valid` 快一倍多）；读过之后，每次写入只碰它经过的那几个对象，所以 1 次写入和 50 次写入几乎一样快。sjson 不检查任何东西，每次写入只是找到位置、把值拼进去再把整份文档复制一遍：单次写入它最快，写入多了每次都要再复制一遍。json-patch 每应用一份补丁都要把文档整个解码再编码。

## 从 lake 的 internal/merge 迁移

这个包是 lake 的 `internal/merge` 独立出来的，语义相同，有四处不同：

- **路径是标准的 JSON Pointer。** lake 的 `"/"` 是文档本身，在这里文档本身是 `""`，而 `"/"` 是名字为空串的成员。lake 的字段路径里没有 `~`，也没有空的名字，所以除了 `"/"` 之外，lake 的路径原样就是 JSON Pointer。
- **文档整个检查。** `internal/merge` 只检查到写入拆开的那些对象为止：不以 `{` 开头的坏文档会被悄悄换掉，合法文档后面多出来的内容会被悄悄丢掉。在这里 `Parse` 对这两种都报错。
- **成员的名字保持原来的写法。** `internal/merge` 把拆开的对象的每个名字解码再重新编码；在这里名字和值一样，原样抄过去。
- **不再用 `encoding/json` 的解码器读文档。** 检查和拆分都是这个包自己做的，不复制、不逐个分配：同样的 1 MB 文档上，一次读取从 7.8 ms 降到 1.6 ms，分配从 13 万次降到 9 次。

写入一个接一个地应用、错误要指明是哪一次写入，这些留在调用方：

```go
doc, err := jpatch.Parse(base)
if err != nil {
	return nil, err
}
for _, e := range entries {
	path := e.Path
	if path == "/" {
		path = ""
	}
	switch e.MergeType {
	case MergeTypeReplace:
		err = doc.Replace(path, e.Body)
	case MergeTypeRFC7396:
		err = doc.MergePatch(path, e.Body)
	}
	if err != nil {
		return nil, fmt.Errorf("merge failed (path=%s tsSeq=%s): %w", e.Path, e.TsSeq, err)
	}
}
return doc.Bytes(), nil
```

## 测试

```bash
go test ./...                                   # 单元测试、RFC 7396 的用例、随机对照
go test -run '^$' -fuzz FuzzCheck -fuzztime 1m  # 检查器对着 encoding/json
go test -run '^$' -fuzz FuzzWrites -fuzztime 1m # 写入对着 RFC 的函数最直白的写法
go test -bench . -benchmem                      # 基准
cd compare && go test ./... && go test -bench . -benchmem # 和 json-patch、sjson 对照
```

## License

MIT
