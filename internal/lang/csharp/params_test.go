package csharp

import "testing"

// Parameters: an extension method's this parameter is its receiver.
func TestParams(t *testing.T) {
	pf, err := New().Parse([]byte("static class E {\n    static int Ext(this string s, int a) { return a; }\n    static int Two(int a, int b) { return a + b; }\n}\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"Ext": 1, "Two": 2}
	for _, s := range pf.Symbols {
		if w, ok := want[s.Name]; ok {
			if s.Metrics == nil || s.Metrics.Params != w {
				t.Errorf("%s: %+v params, want %d", s.Name, s.Metrics, w)
			}
			delete(want, s.Name)
		}
	}
	if len(want) != 0 {
		t.Errorf("not found: %v", want)
	}
}
