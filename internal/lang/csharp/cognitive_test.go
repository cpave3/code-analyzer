package csharp

import "testing"

const cognitiveSample = `class C {
    int Switch10(int x) {
        switch (x) {
            case 1: return 1;
            case 2: return 2;
            case 3: return 3;
            case 4: return 4;
            case 5: return 5;
            case 6: return 6;
            case 7: return 7;
            case 8: return 8;
            case 9: return 9;
            case 10: return 10;
        }
        return 0;
    }
    int Sequential(bool a, bool b, bool c) {
        if (a) { return 1; }
        if (b) { return 2; }
        if (c) { return 3; }
        return 0;
    }
    int Nested(bool a, bool b, bool c) {
        if (a) { if (b) { if (c) { return 1; } } }
        return 0;
    }
    bool And3(bool a, bool b, bool c) { return a && b && c; }
    bool AndOr(bool a, bool b, bool c) { return a && b || c; }
    int Chain(bool a, bool b) {
        if (a) { return 1; } else if (b) { return 2; } else { return 3; }
    }
    int Lambda(int[] xs) {
        return xs.Count(x => x > 0 ? true : false);
    }
    void Caught(System.Action f, bool log) {
        try { f(); } catch (System.Exception) { if (log) { } }
    }
    int Fact(int n) {
        if (n < 2) { return 1; }
        return n * Fact(n - 1);
    }
}
`

// The canonical cases of cognitive complexity.
func TestCognitive(t *testing.T) {
	pf, err := New().Parse([]byte(cognitiveSample))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{
		"Switch10":   1,
		"Sequential": 3,
		"Nested":     6,
		"And3":       1,
		"AndOr":      2,
		"Chain":      3,
		"Lambda":     2, // the ternary is nested in the lambda
		"Caught":     3,
		"Fact":       2,
	}
	for _, s := range pf.Symbols {
		if w, ok := want[s.Name]; ok {
			if s.Metrics == nil || s.Metrics.Cognitive != w {
				t.Errorf("%s: cognitive %+v, want %d", s.Name, s.Metrics, w)
			}
			delete(want, s.Name)
		}
	}
	if len(want) != 0 {
		t.Errorf("not found: %v", want)
	}
}
