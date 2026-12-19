package gdscript

import "testing"

// Each value is worked out by hand from the SonarSource definition
// (G. Ann Campbell, "Cognitive Complexity", 2017): +1 for each if, elif,
// else, match, loop, ternary, run of like boolean operators and recursive
// call; structures nested in another (or in a lambda) add their nesting
// level as well.
const cognitiveSample = `func chain(x):
	if x == 1:
		return 1
	elif x == 2:
		return 2
	elif x == 3:
		return 3
	else:
		return 0

func nested(a, b, c):
	if a:
		for i in b:
			while c:
				pass

func elif_nested(a, b):
	if a:
		pass
	elif b:
		if a:
			pass

func matched(x):
	match x:
		1:
			return 1
		2, 3:
			return 2
		_:
			if x:
				return 3
	return 0

func logic(a, b, c, d):
	if a and b and c or d:
		pass
	return a && b || c and d

func ternary(a, b):
	return 1 if a else (2 if b else 3)

func lambdas(items):
	return items.filter(func(x):
		if x > 0:
			return true
		return false)

func fact(n):
	if n <= 1:
		return 1
	return n * fact(n - 1)

func method_not_recursion(n):
	return self.method_not_recursion(n)

var prop: int = 0:
	set(v):
		if v < 0:
			prop = 0
		else:
			prop = v
`

func TestCognitive(t *testing.T) {
	want := map[string]int{
		"chain":                4, // if, elif, elif, else
		"nested":               6, // if 1, for 2, while 3
		"elif_nested":          4, // if 1, elif 1, if in the elif 2
		"matched":              3, // match 1, if in a section 2
		"logic":                6, // if 1; and-run, or-run 2; &&, ||, and (&&) 3
		"ternary":              3, // ternary 1, the nested ternary 2
		"lambdas":              2, // if in a lambda: 1 + nesting 1
		"fact":                 2, // if 1, recursion 1
		"method_not_recursion": 0, // self.f() is not direct recursion
		"prop":                 2, // if 1, else 1
	}
	pf := parse(t, cognitiveSample)
	seen := 0
	for _, s := range pf.Symbols {
		w, ok := want[s.Name]
		if !ok {
			continue
		}
		seen++
		if s.Metrics.Cognitive != w {
			t.Errorf("%s: cognitive %d, want %d", s.Name, s.Metrics.Cognitive, w)
		}
	}
	if seen != len(want) {
		t.Errorf("measured %d of %d callables", seen, len(want))
	}
}

func TestMetrics(t *testing.T) {
	pf := parse(t, cognitiveSample)
	got := map[string][4]int{}
	for _, s := range pf.Symbols {
		if s.Metrics != nil {
			m := s.Metrics
			got[s.Name] = [4]int{m.Cyclomatic, m.MaxNesting, m.Statements, m.Params}
		}
	}
	want := map[string][4]int{
		"chain":   {4, 1, 5, 1}, // if and 2 elifs; if, then a return per branch
		"nested":  {4, 3, 4, 3}, // if, for, while; depth 3; if, for, while, pass
		"matched": {4, 2, 6, 1}, // two sections (not the _ default) and an if
		"logic":   {8, 1, 3, 4}, // if and 6 boolean operators
		"lambdas": {2, 2, 4, 1}, // the lambda's if; lambda then if
	}
	for name, w := range want {
		if got[name] != w {
			t.Errorf("%s: [cyclomatic nesting statements params] %v, want %v", name, got[name], w)
		}
	}
}
