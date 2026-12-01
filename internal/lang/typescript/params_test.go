package typescript

import "testing"

// Parameters: a this parameter is not counted, a destructured object is one.
func TestParams(t *testing.T) {
	pf, err := New().Parse([]byte(`export function f(this: Window, a: number, b?: string, ...rest: number[]) { return a; }
export const lone = (x: number) => x;
export const bare = x => x;
export const destructured = ({ a, b, c }: { a: number; b: number; c: number }) => a + b + c;
`))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"f": 3, "lone": 1, "bare": 1, "destructured": 1}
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
