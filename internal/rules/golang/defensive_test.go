package golang

import (
	"testing"

	"github.com/cameron/code-evaluator/internal/rules/catalog"
)

func TestNeedlessCheck(t *testing.T) {
	check(t, []tc{{"needless checks", catalog.NeedlessCheck, map[string]string{"a/a.go": `package a

type T struct{ n int }

func Bound() *T {
	t := &T{n: 1}
	if t == nil {
		return nil
	}
	m := make(map[string]int)
	if m != nil {
		m["a"] = 1
	}
	return t
}

func Guarded(t *T) int {
	if t == nil {
		return 0
	}
	n := 1
	if t != nil {
		n = t.n
	}
	return n
}

func Deref(t *T) int {
	n := t.n
	if t == nil {
		return 0
	}
	return n
}

// Near misses.

func Reassigned(f func() *T) *T {
	t := &T{}
	t = f()
	if t == nil {
		return nil
	}
	return t
}

func Looped(ts []*T) *T {
	var t *T
	if t == nil {
		return nil
	}
	for _, x := range ts {
		t = x
	}
	if t != nil {
		return t
	}
	return nil
}

func Method(t *T) bool {
	_ = t.String()
	if t == nil {
		return false
	}
	return true
}

func Conditional(t *T, ok bool) int {
	n := 0
	if ok {
		n = t.n
	}
	if t == nil {
		return 0
	}
	return n
}

func Captured() *T {
	t := &T{}
	reset := func() { t = nil }
	reset()
	if t == nil {
		return nil
	}
	return t
}

func Addressed(load func(**T)) *T {
	t := &T{}
	load(&t)
	if t == nil {
		return nil
	}
	return t
}

func (t *T) String() string { return "" }
`}, []string{
		"advisory:`t == nil` is never true here: `t := &T{n: 1}` cannot be nil. Remove the check",
		"advisory:`m != nil` is always true here: `m := make(map[string]int)` cannot be nil",
		"advisory:`t != nil` is always true here: the earlier `if t == nil { return 0 }` in this block already returned when it was",
		"advisory:`t == nil` is never true here: the earlier `n := t.n` in this block would have panicked first if it were",
	}}})
}
