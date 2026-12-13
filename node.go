package jpatch

import (
	"bytes"
	"hash/maphash"
)

// node 是一个 JSON 值：要么是它写入时的文本，要么——一旦有写入进入了它——
// 是一个对象按顺序排列的成员。成员本身也是 node，所以文档只沿着写入经过的
// 路径被打开。
//
// 文本总是 check 检查过的，所以打开一个 node 不会失败。零值的 node 没有
// 文本也没打开过：它是 null。
type node struct {
	in         *text   // 值写入时所在的文本；打开之后是 nil
	start, end int     // 值是 in.data[start:end]
	obj        *object // 打开之后的成员
}

// object 是一个打开了的对象。
type object struct {
	members []member // 按顺序排列；被删除的成员留在原位，key 是 nil
	removed int      // members 里被删除的成员有多少
	// table 是按名字找成员用的散列表，开放定址，大小是 2 的幂，至少一半
	// 空着。成员不超过 few 个的对象没有它，找的时候挨个比。被删除的成员在
	// 表里的那一格留着不动：它指着一个 key 是 nil 的成员，跟谁都对不上。
	table []slot
	used  int // table 里占了多少格，指着已删除成员的也算
}

// member 是对象的一个成员。key 是它的名字写入时的原文，带着引号：没有写入
// 碰过的名字，写出去时和读进来时一字不差。
type member struct {
	key []byte
	node
}

// slot 是散列表的一格。
type slot struct {
	hash uint32
	at   uint32 // 成员在 members 里的位置加一；0 表示这一格空着
}

// few 是不建散列表的对象最多有多少个成员。
const few = 8

// seed 每个进程各不相同，所以没有人能事先凑出一批散列到同一格的名字。
var seed = maphash.MakeSeed()

func hashOf(name []byte) uint32 { return uint32(maphash.Bytes(seed, name)) }

// named 报告这个成员的名字是不是 name。
func (m *member) named(name []byte) bool {
	if m.key == nil {
		return false
	}
	if bytes.IndexByte(m.key, '\\') < 0 {
		return bytes.Equal(m.key[1:len(m.key)-1], name)
	}
	var buf [64]byte
	return bytes.Equal(unquote(buf[:0], m.key), name)
}

// open 把这个值拆成它的成员。不是对象的值会变成一个空对象：两种写入都这样
// 处理挡在路上的任何东西，就像 RFC 7396 处理不是对象的目标一样。
func (n *node) open() *object {
	if n.obj != nil {
		return n.obj
	}
	o := &object{}
	if in := n.in; in != nil && in.data[n.start] == '{' {
		count := 0
		if s := in.span(n.start); s != nil {
			count = s.n // 大的对象：有多少成员，检查时数过了
		} else {
			for r := read(in, n.start); ; count++ { // 小的对象：现数一遍
				_, value, ok := r.name()
				if !ok {
					break
				}
				r.after(in.valueEnd(value))
			}
		}
		o.members = make([]member, 0, count)
		for r := read(in, n.start); ; {
			key, value, ok := r.name()
			if !ok {
				break
			}
			end := in.valueEnd(value)
			r.after(end)
			o.members = append(o.members, member{key, node{in: in, start: value, end: end}})
		}
		o.rebuild(2*len(o.members) + 2)
	}
	*n = node{obj: o}
	return o
}

// rebuild 去掉被删除的成员留下的空位，再按现有的成员重建散列表，表里至少
// 有 slots 格。两个成员同名时，以后一个为准，前一个被删除。
//
// members 里的位置变了，所以指向 members 内部的指针从此作废：调用它的时候，
// 手里不能留着这样的指针。
func (o *object) rebuild(slots int) {
	if o.removed > 0 {
		live := o.members[:0]
		for _, m := range o.members {
			if m.key != nil {
				live = append(live, m)
			}
		}
		for i := len(live); i < len(o.members); i++ {
			o.members[i] = member{} // 不再让这些位置拖住它们原来指着的内存
		}
		o.members, o.removed = live, 0
	}
	o.table, o.used = nil, 0
	var buf [64]byte
	if len(o.members) <= few {
		for i := 1; i < len(o.members); i++ {
			if j := o.find(unquote(buf[:0], o.members[i].key)); j < i {
				o.members[j] = member{}
				o.removed++
			}
		}
		return
	}
	size := 16
	for size < slots {
		size *= 2
	}
	o.table = make([]slot, size)
	for i := range o.members {
		o.index(i, unquote(buf[:0], o.members[i].key))
	}
}

// index 把 members[i] 记进散列表，name 是它的名字。表里已经有同名的成员时，
// 那个成员被删除，它的那一格改指这一个。
func (o *object) index(i int, name []byte) {
	hash, mask := hashOf(name), uint32(len(o.table)-1)
	at := hash & mask
	for ; o.table[at].at != 0; at = (at + 1) & mask {
		if s := o.table[at]; s.hash == hash && o.members[s.at-1].named(name) {
			o.members[s.at-1] = member{}
			o.removed++
			o.table[at].at = uint32(i + 1)
			return
		}
	}
	o.table[at] = slot{hash, uint32(i + 1)}
	o.used++
}

// find 返回名为 name 的成员在 members 里的位置；没有这个成员时返回 -1。
func (o *object) find(name []byte) int {
	if o.table == nil {
		for i := range o.members {
			if o.members[i].named(name) {
				return i
			}
		}
		return -1
	}
	hash, mask := hashOf(name), uint32(len(o.table)-1)
	for at := hash & mask; ; at = (at + 1) & mask {
		switch s := o.table[at]; {
		case s.at == 0:
			return -1
		case s.hash == hash && o.members[s.at-1].named(name):
			return int(s.at - 1)
		}
	}
}

// member 返回名为 name 的成员；没有的话就添加一个，值为 null，排在最后。
// 添加时，成员的名字写成 key；key 是 nil 时，按 name 现写一个。
func (o *object) member(key, name []byte) *node {
	if i := o.find(name); i >= 0 {
		return &o.members[i].node
	}
	if key == nil {
		key = quote(nil, name)
	}
	o.members = append(o.members, member{key: key})
	switch {
	case o.table == nil && len(o.members) <= few:
	case o.table == nil || (o.used+1)*2 > len(o.table):
		o.rebuild(4 * len(o.members)) // 留出余地：重建一次，够再添这么多成员
	default:
		o.index(len(o.members)-1, name)
	}
	return &o.members[len(o.members)-1].node // 重建不改变成员的先后，新成员还是最后一个
}

// remove 删除名为 name 的成员，如果有的话。
func (o *object) remove(name []byte) {
	i := o.find(name)
	if i < 0 {
		return
	}
	o.members[i] = member{}
	o.removed++
	// 被删除的成员只占着位置。占掉一半以上时把它们挤掉，这样一个成员被
	// 反复删除又设置的对象，大小始终跟着它实际有的成员走。
	if o.removed > 32 && o.removed > len(o.members)/2 {
		o.rebuild(4 * (len(o.members) - o.removed))
	}
}

// patch 把从 in.data[i] 开始的那份 JSON Merge Patch 合并进这个值，返回补丁
// 之后的位置。它就是 RFC 7396（第 2 节）定义的 MergePatch，逐行对应：
//
//	define MergePatch(Target, Patch):
//	  if Patch is an Object:
//	    if Target is not an Object:
//	      Target = {} # Ignore the contents and set it to an empty Object
//	    for each Name/Value pair in Patch:
//	      if Value is null:
//	        if Name exists in Target:
//	          remove the Name/Value pair from Target
//	      else:
//	        Target[Name] = MergePatch(Target[Name], Value)
//	    return Target
//	  else:
//	    return Patch
//
// 不是对象的补丁会替换这个值，并按写入时的原样保留：数组保持完整，里面的
// null 也包括在内。
//
// 补丁从头到尾只走一遍：成员的值是对象时，不先量它到哪里为止，而是直接
// 进去，由这次调用把它之后的位置带回来。
func (n *node) patch(in *text, i int) int {
	if in.data[i] != '{' {
		end := in.valueEnd(i)
		*n = node{in: in, start: i, end: end}
		return end
	}
	o := n.open()
	var buf [64]byte
	for r := read(in, i); ; {
		key, value, ok := r.name()
		if !ok {
			return value
		}
		name := unquote(buf[:0], key)
		if in.data[value] == 'n' { // null，以 n 开头的值只有它
			o.remove(name)
			r.after(value + len("null"))
			continue
		}
		// 新成员的名字按补丁里写的原样。
		r.after(o.member(key, name).patch(in, value))
	}
}

// appendTo 把这个值以 JSON 追加到 out 后面：没打开过就写它的原文，打开过
// 就写它的成员。
func (n *node) appendTo(out []byte) []byte {
	if n.obj == nil {
		if n.in == nil {
			return append(out, "null"...)
		}
		return append(out, n.in.data[n.start:n.end]...)
	}
	out = append(out, '{')
	first := true
	for i := range n.obj.members {
		m := &n.obj.members[i]
		if m.key == nil {
			continue
		}
		if !first {
			out = append(out, ',')
		}
		first = false
		out = append(out, m.key...)
		out = append(out, ':')
		out = m.appendTo(out)
	}
	return append(out, '}')
}

// size 是 appendTo 会追加多少字节，一个不差。
func (n *node) size() int {
	if n.obj == nil {
		if n.in == nil {
			return len("null")
		}
		return n.end - n.start
	}
	size, live := len("{}"), 0
	for i := range n.obj.members {
		if m := &n.obj.members[i]; m.key != nil {
			size += len(m.key) + len(":") + m.size()
			live++
		}
	}
	if live > 1 {
		size += live - 1 // 成员之间的逗号
	}
	return size
}
