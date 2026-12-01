package typescript

import "testing"

const cognitiveSample = `export function switch10(x: number): number {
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

export function sequential(a: boolean, b: boolean, c: boolean): number {
  if (a) { return 1; }
  if (b) { return 2; }
  if (c) { return 3; }
  return 0;
}

export function nested(a: boolean, b: boolean, c: boolean): number {
  if (a) {
    if (b) {
      if (c) { return 1; }
    }
  }
  return 0;
}

export function and3(a: boolean, b: boolean, c: boolean) { return a && b && c; }

export function andOr(a: boolean, b: boolean, c: boolean) { return a && b || c; }

export function coalesce(a?: string, b?: string) { return a ?? b ?? ""; }

export function chain(a: boolean, b: boolean): number {
  if (a) {
    return 1;
  } else if (b) {
    return 2;
  } else {
    return 3;
  }
}

export function callback(xs: number[]): number[] {
  return xs.map((x) => {
    if (x > 0) { return x; }
    return 0;
  });
}

export const ternaries = (x: boolean, y: boolean) => (x ? (y ? 1 : 2) : 3);

export function caught(f: () => void, log: boolean) {
  try {
    f();
  } catch (e) {
    if (log) { console.log(e); }
  }
}

export function fact(n: number): number {
  if (n < 2) { return 1; }
  return n * fact(n - 1);
}

export function labelled(rows: number[][]) {
  outer: for (const r of rows) {
    for (const v of r) {
      if (v < 0) { continue outer; }
    }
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
		"switch10":   1,
		"sequential": 3,
		"nested":     6,
		"and3":       1,
		"andOr":      2,
		"coalesce":   1,
		"chain":      3,
		"callback":   2, // the if is nested in the arrow function
		"ternaries":  3, // 1 + (1 + 1 nesting)
		"caught":     3, // catch 1, if nested in it 2
		"fact":       2,
		"labelled":   1 + 2 + 3 + 1,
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
