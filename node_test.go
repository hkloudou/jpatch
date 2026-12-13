package jpatch

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"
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

// taken 数出 o 的散列表里有多少格不是空的。
func taken(o *object) (n int) {
	for _, s := range o.table {
		if s.at != 0 {
			n++
		}
	}
	return n
}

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
		if err := d.MergePatch("/", []byte(p)); err != nil {
			t.Fatal(err)
		}
	}
	root := d.root.obj
	if len(root.members) > 200 || root.removed > len(root.members) || len(root.table) > 1024 || taken(root) != root.live() {
		t.Errorf("the document holds %d members, %d of them removed, in a table of %d with %d taken", len(root.members), root.removed, len(root.table), taken(root))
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
			// 散列表里恰好是还在的成员，一个不多，而且至少一半空着。
			if o.live() != len(list) || (o.table != nil && (taken(o) != o.live() || 2*o.live() > len(o.table))) || (o.table == nil && o.live() > few) {
				t.Fatalf("round %d, step %d: %d members for %d, %d removed, a table of %d with %d taken", round, step, len(o.members), len(list), o.removed, len(o.table), taken(o))
			}
		}
	}
}

// within 运行 f，它用的时间超过 limit 就算失败。limit 比该用的时间宽出几个
// 数量级：这里要分清的是“读一遍”和“读几万遍”，不是快一点慢一点。
func within(t *testing.T, limit time.Duration, what string, f func()) {
	t.Helper()
	begun := time.Now()
	f()
	if took := time.Since(begun); took > limit {
		t.Errorf("%s took %v", what, took)
	}
}

// TestSettingAndRemovingOneNameOverAndOver：一个成员很多的对象里，同一个名字
// 被设置、删除、再设置，几万次。每一次的代价都一样：删除不在散列表里留下
// 任何东西，所以找这个名字的路不会越走越长。（留下记号的话，第 k 次要走过
// 前 k 次留下的记号，六万次就是十八亿步。）
func TestSettingAndRemovingOneNameOverAndOver(t *testing.T) {
	const n = 60_000
	var wide strings.Builder
	wide.WriteByte('{')
	for i := 0; i < n; i++ {
		fmt.Fprintf(&wide, `"k%d":1,`, i)
	}
	// 在一份补丁里：同一个名字设置了又删除。
	patch := wide.String() + strings.Repeat(`"x":1,"x":null,`, n) + `"z":1}`
	within(t, 20*time.Second, "one patch that sets and removes a name 60,000 times", func() {
		out, err := MergePatch([]byte(`{}`), []byte(patch))
		if err != nil || len(out) != wide.Len()+len(`"z":1}`) {
			t.Errorf("%d bytes, %v", len(out), err)
		}
	})
	// 在许多份补丁里。
	d, err := Parse([]byte(wide.String() + `"z":1}`))
	if err != nil {
		t.Fatal(err)
	}
	within(t, 20*time.Second, "60,000 patches that set and remove a name", func() {
		for i := 0; i < n; i++ {
			body := `{"lock":true}`
			if i%2 == 1 {
				body = `{"lock":null}`
			}
			if err := d.MergePatch("/", []byte(body)); err != nil {
				t.Fatal(err)
			}
		}
	})
	root := d.root.obj
	if root.live() != n+1 || len(root.members) > 2*root.live() || taken(root) != n+1 {
		t.Errorf("%d members, %d of them removed, %d in the table", len(root.members), root.removed, taken(root))
	}
}

// TestLookingUpANameDoesNotReadTheOthers：找一个名字，不必把对象里别的名字
// 读一遍。这里的对象只有几个成员，每个的名字都有几十万字节长、带着转义；
// 一份补丁在它上面找几万次。每次要是都把那几个名字解码一遍，就是几百 GB。
func TestLookingUpANameDoesNotReadTheOthers(t *testing.T) {
	const long = 200_000
	for _, count := range []int{few - 1, few + 2} { // 挨个比的对象，和查散列表的对象
		var members []string
		for i := 0; i < count; i++ {
			members = append(members, fmt.Sprintf(`"\n%d%s":1`, i, strings.Repeat("x", long)))
		}
		doc := "{" + strings.Join(members, ",") + "}"
		within(t, 20*time.Second, fmt.Sprintf("40,000 lookups in an object of %d long names", count), func() {
			patch := "{" + strings.Repeat(`"q":1,"q":null,`, 20_000) + `"q":2}`
			out, err := MergePatch([]byte(doc), []byte(patch))
			if err != nil || len(out) != len(doc)+len(`,"q":2`) {
				t.Errorf("%d bytes, %v", len(out), err)
			}
		})
	}
}
