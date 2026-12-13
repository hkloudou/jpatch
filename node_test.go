package jpatch

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

// parsed 返回 raw 这段 JSON 的 node。
func parsed(t *testing.T, raw string) *node {
	t.Helper()
	n, err := check(raw, MaxDepth)
	if err != nil {
		t.Fatalf("check(%s): %v", raw, err)
	}
	return &n
}

func written(n *node) string { return string(n.appendTo(nil)) }

// TestNode_Open：打开后的对象就是它按顺序排列的成员，每个成员带着写入时的
// 原文；不是对象的值打开后是一个空对象。
func TestNode_Open(t *testing.T) {
	u := "\\" + "u" // 一个 JSON unicode 转义，这样拼写是为了它在到这里的途中不被任何东西解码
	for raw, want := range map[string]string{
		`{}`:                                    `{}`,
		`{"a":1}`:                               `{"a":1}`,
		`{ "a" : 1 , "b" : [ 1 , 2 ] }`:         `{"a":1,"b":[ 1 , 2 ]}`, // 对象自身的空白去掉，成员的空白保留
		`{"z":{"y":1,"x":2},"a":"s"}`:           `{"z":{"y":1,"x":2},"a":"s"}`,
		`{"a":1,"b":2,"a":3}`:                   `{"b":2,"a":3}`, // 同一个名字出现两次：以后一个为准
		`{"a":1,"a":2,"a":3}`:                   `{"a":3}`,
		`{"a":1,"` + u + `0061":2}`:             `{"` + u + `0061":2}`, // 写法不同，名字相同
		`{"a\/b":1,"caf` + u + `00e9":{"k":1}}`: `{"a\/b":1,"caf` + u + `00e9":{"k":1}}`,
		`5`:                                     `{}`,
		`"s"`:                                   `{}`,
		`null`:                                  `{}`,
		`[{"a":1}]`:                             `{}`,
	} {
		n := parsed(t, raw)
		if got := written(n); got != raw {
			t.Errorf("%s, unopened, writes %s", raw, got)
		}
		n.open()
		if got := written(n); got != want || n.size() != len(want) {
			t.Errorf("open(%s) writes %s (measured as %d bytes), want %s", raw, got, n.size(), want)
		}
		n.open()
		if got := written(n); got != want {
			t.Errorf("open(%s) a second time writes %s", raw, got)
		}
	}
	var zero node
	if written(&zero) != `null` || zero.size() != 4 {
		t.Errorf("the zero node writes %s", written(&zero))
	}
	if zero.open(); written(&zero) != `{}` {
		t.Errorf("the zero node, opened, writes %s", written(&zero))
	}
}

// TestNode_MemberAndRemove：要取的成员不存在时，会作为 null 添加，排在其他
// 成员之后；被删除的成员不再出现在写出的内容里，并且可以再次添加。
func TestNode_MemberAndRemove(t *testing.T) {
	n := parsed(t, `{"a":1,"b":2}`)
	o := n.open()
	member := func(name string) *node { return o.member(nil, []byte(name)) }
	if got := written(member("a")); got != `1` {
		t.Errorf(`member("a") = %s`, got)
	}
	if got := written(member("c")); got != `null` || written(n) != `{"a":1,"b":2,"c":null}` {
		t.Errorf(`member("c") = %s, the object %s`, got, written(n))
	}
	o.remove([]byte("a"))
	o.remove([]byte("nothing"))
	if got := written(n); got != `{"b":2,"c":null}` {
		t.Errorf("after a removal: %s", got)
	}
	*member("a") = *parsed(t, `7`)
	o.remove([]byte("b"))
	o.remove([]byte("c"))
	if got := written(n); got != `{"a":7}` || n.size() != len(got) {
		t.Errorf("after adding it again: %s", got)
	}
	if o.find([]byte("b")) >= 0 {
		t.Error("a removed member is found")
	}
}

// TestRemovedMembersDoNotPileUp：一个对象里的成员被反复删除又设置，它占的
// 地方始终跟着它实际有的成员走，成员的顺序和内容不受影响。
func TestRemovedMembersDoNotPileUp(t *testing.T) {
	d, err := Parse([]byte(`{"keep":{"first":1},"k0":0}`))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10_000; i++ {
		// 删掉上一轮的成员，设置这一轮的；每隔几轮留下一个。
		p := fmt.Sprintf(`{"k%d":null,"k%d":%d,"keep":{"n%d":null,"n%d":{"v":%d}}}`, i, i+1, i+1, i, i+1, i+1)
		if i%1000 == 999 {
			p = fmt.Sprintf(`{"k%d":%d,"stay%d":%d}`, i+1, i+1, i, i)
		}
		if err := d.MergePatch("", []byte(p)); err != nil {
			t.Fatal(err)
		}
	}
	root := d.root.obj
	if len(root.members) > 200 || root.removed > len(root.members) || len(root.table) > 1024 || root.used*2 > len(root.table) {
		t.Errorf("the document holds %d members, %d of them removed, in a table of %d with %d used", len(root.members), root.removed, len(root.table), root.used)
	}
	got := d.String()
	for _, want := range []string{`{"keep":{"first":1,`, `"n9999":{"v":9999}}`, `"stay999":999,`, `"stay9999":9999}`, `"k10000":10000,`} {
		if !strings.Contains(got, want) {
			t.Errorf("the document lacks %s", want)
		}
	}
	if strings.Count(got, `"stay`) != 10 || strings.Count(got, `"k`) != 12 { // "keep"、每个 stay 那一轮没删的 k（十个）、最后设置的 k
		t.Errorf("the document: %.300s…", got)
	}
	// 留下来的成员保持它们被加进来的先后。
	if a, b, c := strings.Index(got, `"stay999"`), strings.Index(got, `"stay1999"`), strings.Index(got, `"stay9999"`); !(a < b && b < c) {
		t.Errorf("the members that stayed are out of order: %d, %d, %d", a, b, c)
	}
	// 而且每个都还找得到、改得了。
	if err := d.Replace("/stay4999", []byte(`"x"`)); err != nil || !strings.Contains(d.String(), `"stay4999":"x"`) {
		t.Errorf("a member that stayed, replaced: %v", err)
	}
}

// TestObject_AgreesWithAList：在一个对象上随机地取成员、设置成员、删除成员，
// 每一步之后都与最直白的做法——一个按顺序排列的列表，找的时候挨个比——
// 写出来的相同。对象从几个成员到几百个成员都有，名字有带转义的，开头的
// 文本里有重名的：成员少时挨个比、成员多时查散列表、表满了重建、删多了
// 挤掉空位，这些都会走到。
func TestObject_AgreesWithAList(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	u := "\\" + "u"
	type pair struct{ key, name, value string }
	// spell 把一个名字写成 JSON 字符串，有时给第一个字符用上转义。
	spell := func(name string) string {
		if len(name) > 0 && r.Intn(4) == 0 {
			return fmt.Sprintf(`"%s%04x%s"`, u, name[0], name[1:])
		}
		return `"` + name + `"`
	}
	for round := 0; round < 300; round++ {
		space := 1 + r.Intn(60)<<uint(r.Intn(4)) // 名字从多大的范围里取：小了常重名，大了成员多
		name := func() string { return fmt.Sprintf("n%d", r.Intn(space)) }
		var list []pair
		set := func(key, name, value string) {
			for i := range list {
				if list[i].name == name {
					list[i].value = value
					return
				}
			}
			list = append(list, pair{key, name, value})
		}
		drop := func(name string) {
			for i := range list {
				if list[i].name == name {
					list = append(list[:i], list[i+1:]...)
					return
				}
			}
		}
		// 开头的文本：重名时以后一个为准，前一个连位置一起没了。
		var text []string
		for i, n := 0, r.Intn(2*space); i < n; i++ {
			name, key, value := name(), "", fmt.Sprint(i)
			key = spell(name)
			drop(name)
			set(key, name, value)
			text = append(text, key+":"+value)
		}
		n := parsed(t, "{"+strings.Join(text, ",")+"}")
		o := n.open()
		for step := 0; step < 400; step++ {
			name := name()
			switch r.Intn(5) {
			case 0, 1:
				value := fmt.Sprintf(`"s%d"`, step)
				*o.member(nil, []byte(name)) = *parsed(t, value)
				set(`"`+name+`"`, name, value)
			case 2: // 像补丁添加成员那样，名字的写法由调用方给
				key := spell(name)
				if o.find([]byte(name)) < 0 {
					set(key, name, "null")
				}
				o.member([]byte(key), []byte(name))
			default:
				had := o.find([]byte(name)) >= 0
				o.remove([]byte(name))
				drop(name)
				if had && o.removed > 32 && o.removed > len(o.members)/2 {
					t.Fatalf("round %d, step %d: after a removal, %d of %d members are removed ones", round, step, o.removed, len(o.members))
				}
			}
			if step%7 != 0 && step != 399 {
				continue
			}
			var want []string
			for _, p := range list {
				want = append(want, p.key+":"+p.value)
			}
			if got, want := written(n), "{"+strings.Join(want, ",")+"}"; got != want || n.size() != len(want) {
				t.Fatalf("round %d, step %d:\n  got  %s\n  want %s", round, step, got, want)
			}
			if live := len(o.members) - o.removed; live != len(list) || (o.table != nil && o.used*2 > len(o.table)) {
				t.Fatalf("round %d, step %d: %d members for %d, %d removed, a table of %d with %d used", round, step, len(o.members), len(list), o.removed, len(o.table), o.used)
			}
		}
	}
}
