package jpatch

import (
	"errors"
	"reflect"
	"testing"
)

// TestSplit：路径在 "/" 处拆成名字，别处都不拆，名字原样使用。"/" 是文档
// 本身，一个名字也没有。
func TestSplit(t *testing.T) {
	for path, want := range map[string][]string{
		"/":                 nil,
		"/user":             {"user"},
		"/user/profile":     {"user", "profile"},
		"/a/b/c/d/e":        {"a", "b", "c", "d", "e"},
		"/_private/$config": {"_private", "$config"},
		"/user123/item456":  {"user123", "item456"},
		"/a.b":              {"a.b"},
		"/a.b/c-d":          {"a.b", "c-d"},
		"/0/-/1e3":          {"0", "-", "1e3"},
		"/a b/é/\"\\":       {"a b", "é", "\"\\"},
		"/ ":                {" "},
		"/c%d/e^f/g|h":      {"c%d", "e^f", "g|h"},
		"/*/#/?/@":          {"*", "#", "?", "@"},
		"/\x00/\xff":        {"\x00", "\xff"},
	} {
		got, err := split(nil, path)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("split(%q) = %q, %v; want %q", path, got, err, want)
		}
	}
	// 不以 "/" 开头；名字是空的；有 "~"。
	for _, path := range []string{
		"", "a", " ", " /", "a/b", "user.name",
		"//", "///", "/a/", "//a", "/a//b", "/a/b/",
		"/~", "/a~", "/a~0b", "/a~1b", "/~0", "/a/b~x", "/a/~/b",
	} {
		if got, err := split(nil, path); !errors.Is(err, ErrPath) {
			t.Errorf("split(%q) = %q, %v; want ErrPath", path, got, err)
		}
	}
	// 名字追加在给它的那些后面，而且就是路径的一段。
	var few [4]string
	if got, err := split(few[:0], "/a/b"); err != nil || len(got) != 2 || &got[0] != &few[0] {
		t.Errorf("split into a buffer: %q, %v", got, err)
	}
}
