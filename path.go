package jpatch

import (
	"fmt"
	"strings"
)

// split 把一个路径拆成它依次经过的名字："/" 是文档本身，一个名字也没有；
// "/user/name" 是 "user"，然后是 "name"。"/" 是唯一的分隔符，名字原样使用，
// 没有转义：所以 "/a.b" 是一个名字，而名字里带 "/" 的成员没有路径。
//
// 路径必须以 "/" 开头，空串不是路径；名字不能是空的（"//"，或者末尾多出
// 一个 "/"）；路径里不能有 "~"——这样，照 JSON Pointer 的习惯把 "/" 写成
// "~1" 的路径会被拒绝，而不是悄悄指到另一个名字上去。
//
// 名字追加到 names 后面返回，它们都是 path 的一段，不另外分配内存。
func split(names []string, path string) ([]string, error) {
	if path == "" || path[0] != '/' {
		return nil, fmt.Errorf("%w: %q does not begin with \"/\"", ErrPath, path)
	}
	if path == "/" {
		return names, nil
	}
	if strings.IndexByte(path, '~') >= 0 {
		return nil, fmt.Errorf("%w: %q has a \"~\" in it", ErrPath, path)
	}
	for rest := path[1:]; ; {
		name, more, found := strings.Cut(rest, "/")
		if name == "" {
			return nil, fmt.Errorf("%w: %q has a name that is empty", ErrPath, path)
		}
		names = append(names, name)
		if !found {
			return names, nil
		}
		rest = more
	}
}
