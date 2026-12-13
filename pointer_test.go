package jpatch

import (
	"errors"
	"reflect"
	"testing"
)

// TestSplit：路径按 RFC 6901 拆成名字。"" 是文档本身；"/" 是唯一的分隔符；
// "~1" 是名字里的 "/"，"~0" 是名字里的 "~"。
func TestSplit(t *testing.T) {
	for path, want := range map[string][]string{
		"":                  nil,
		"/":                 {""},
		"//":                {"", ""},
		"/user":             {"user"},
		"/user/":            {"user", ""},
		"/user/profile":     {"user", "profile"},
		"/a/b/c/d/e":        {"a", "b", "c", "d", "e"},
		"/_private/$config": {"_private", "$config"},
		"/a.b":              {"a.b"},
		"/a.b/c-d":          {"a.b", "c-d"},
		"/0/-/1e3":          {"0", "-", "1e3"},
		"/a~1b":             {"a/b"},
		"/a~0b":             {"a~b"},
		"/~0~1~1~0":         {"~//~"},
		"/~01":              {"~1"}, // 先认出 "~0"，剩下的 "1" 只是 "1"
		"/~10":              {"/0"},
		"/a b/é/\"\\":       {"a b", "é", "\"\\"},
		"/k/~1/~0/k":        {"k", "/", "~", "k"},
		// RFC 6901 第 5 节的例子
		"/foo":   {"foo"},
		"/foo/0": {"foo", "0"},
		"/a~1b ": {"a/b "},
		"/c%d":   {"c%d"},
		"/e^f":   {"e^f"},
		"/g|h":   {"g|h"},
		"/i\\j":  {"i\\j"},
		"/k\"l":  {"k\"l"},
		"/ ":     {" "},
		"/m~0n":  {"m~n"},
	} {
		got, err := split(nil, path)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("split(%q) = %q, %v; want %q", path, got, err, want)
		}
		if back := Pointer(got...); back != path {
			t.Errorf("Pointer(%q) = %q, want %q", got, back, path)
		}
	}
	for _, path := range []string{"a", " ", "a/b", "~0", "/~", "/a~", "/a~2", "/a~/b", "/~~", "/a/b~x"} {
		if got, err := split(nil, path); !errors.Is(err, ErrPath) {
			t.Errorf("split(%q) = %q, %v; want ErrPath", path, got, err)
		}
	}
}

func TestPointer(t *testing.T) {
	for _, tt := range []struct {
		names []string
		want  string
	}{
		{nil, ""},
		{[]string{""}, "/"},
		{[]string{"user", "name"}, "/user/name"},
		{[]string{"a/b", "c~d"}, "/a~1b/c~0d"},
		{[]string{"~1"}, "/~01"},
		{[]string{"a.b", "", "0"}, "/a.b//0"},
	} {
		if got := Pointer(tt.names...); got != tt.want {
			t.Errorf("Pointer(%q) = %q, want %q", tt.names, got, tt.want)
		}
		if back, err := split(nil, tt.want); err != nil || !reflect.DeepEqual(back, tt.names) {
			t.Errorf("split(%q) = %q, %v; want %q", tt.want, back, err, tt.names)
		}
	}
}
