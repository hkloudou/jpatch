package jpatch

import (
	"fmt"
	"strings"
)

// Pointer 把依次经过的名字写成一个 JSON Pointer（RFC 6901）：名字里的 "~"
// 写成 "~0"，"/" 写成 "~1"。一个名字都不给时，它是 ""，即文档本身。
//
//	Pointer("user", "name") // "/user/name"
//	Pointer("a/b", "c~d")   // "/a~1b/c~0d"
func Pointer(names ...string) string {
	var path strings.Builder
	for _, name := range names {
		path.WriteByte('/')
		for i := 0; i < len(name); i++ {
			switch name[i] {
			case '~':
				path.WriteString("~0")
			case '/':
				path.WriteString("~1")
			default:
				path.WriteByte(name[i])
			}
		}
	}
	return path.String()
}

// split 把一个 JSON Pointer 拆成它依次经过的名字："" 是文档本身，
// "/user/name" 是 "user"，然后是 "name"。"/" 是唯一的分隔符，所以 "/a.b"
// 是一个名字；"/" 这个路径本身是名字为空串的那个成员。
//
// 名字追加到 names 后面返回，这样路径不长的时候不必为它们分配内存。
func split(names []string, path string) ([]string, error) {
	if path == "" {
		return names, nil
	}
	if path[0] != '/' {
		return nil, fmt.Errorf("%w: %q does not begin with \"/\"", ErrPath, path)
	}
	for rest := path[1:]; ; {
		name, more, found := strings.Cut(rest, "/")
		names = append(names, name)
		if !found {
			break
		}
		rest = more
	}
	for i, name := range names {
		if strings.IndexByte(name, '~') < 0 {
			continue
		}
		var unescaped strings.Builder
		for j := 0; j < len(name); j++ {
			c := name[j]
			if c == '~' {
				switch j++; {
				case j < len(name) && name[j] == '0':
					c = '~'
				case j < len(name) && name[j] == '1':
					c = '/'
				default:
					return nil, fmt.Errorf("%w: in %q a \"~\" is not followed by \"0\" or \"1\"", ErrPath, path)
				}
			}
			unescaped.WriteByte(c)
		}
		names[i] = unescaped.String()
	}
	return names, nil
}
