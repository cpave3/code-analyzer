package golang

import "testing"

// Parameters are counted per name; the receiver is not a parameter.
func TestParams(t *testing.T) {
	pf, err := New().Parse([]byte("package c\n\ntype T struct{}\n\nfunc (t *T) Method(a, b int, c string, d ...int) {}\n\nfunc unnamed(int, string) {}\n\nfunc none() {}\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"Method": 4, "unnamed": 2, "none": 0}
	for _, s := range pf.Symbols {
		if w, ok := want[s.Name]; ok {
			if s.Metrics.Params != w {
				t.Errorf("%s: %d params, want %d", s.Name, s.Metrics.Params, w)
			}
			delete(want, s.Name)
		}
	}
	if len(want) != 0 {
		t.Errorf("not found: %v", want)
	}
}
