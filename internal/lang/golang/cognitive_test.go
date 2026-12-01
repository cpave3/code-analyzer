package golang

import "testing"

const cognitiveSample = `package c

func switch10(x int) int {
	switch x {
	case 1:
		return 1
	case 2:
		return 2
	case 3:
		return 3
	case 4:
		return 4
	case 5:
		return 5
	case 6:
		return 6
	case 7:
		return 7
	case 8:
		return 8
	case 9:
		return 9
	case 10:
		return 10
	}
	return 0
}

func sequential(a, b, c bool) int {
	if a {
		return 1
	}
	if b {
		return 2
	}
	if c {
		return 3
	}
	return 0
}

func nested(a, b, c bool) int {
	if a {
		if b {
			if c {
				return 1
			}
		}
	}
	return 0
}

func and3(a, b, c bool) bool { return a && b && c }

func andOr(a, b, c bool) bool { return a && b || c }

func grouped(a, b, c bool) bool { return a && (b && c) }

func chain(a, b bool) int {
	if a {
		return 1
	} else if b {
		return 2
	} else {
		return 3
	}
}

func closure(xs []int) func() int {
	return func() int {
		if len(xs) > 0 {
			return xs[0]
		}
		return 0
	}
}

func fact(n int) int {
	if n < 2 {
		return 1
	}
	return n * fact(n-1)
}

func labelled(rows [][]int) int {
outer:
	for _, r := range rows {
		for _, v := range r {
			if v < 0 {
				break outer
			}
		}
	}
	return 0
}
`

// The canonical cases of cognitive complexity.
func TestCognitive(t *testing.T) {
	pf, err := New().Parse([]byte(cognitiveSample))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{
		"switch10":   1, // a switch as a whole
		"sequential": 3,
		"nested":     6, // 1 + 2 + 3
		"and3":       1, // one sequence of like operators
		"andOr":      2,
		"grouped":    1, // parentheses do not break a sequence
		"chain":      3, // if, else if, else: no nesting increment
		"closure":    2, // the if is nested in a closure
		"fact":       2, // if, and direct recursion
		"labelled":   1 + 2 + 3 + 1,
	}
	for _, s := range pf.Symbols {
		if w, ok := want[s.Name]; ok {
			if s.Metrics.Cognitive != w {
				t.Errorf("%s: cognitive %d, want %d", s.Name, s.Metrics.Cognitive, w)
			}
			delete(want, s.Name)
		}
	}
	if len(want) != 0 {
		t.Errorf("not found: %v", want)
	}
}
