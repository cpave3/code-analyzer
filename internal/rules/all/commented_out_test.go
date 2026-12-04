package all

import (
	"testing"

	lcs "github.com/cameron/code-evaluator/internal/lang/csharp"
	lgo "github.com/cameron/code-evaluator/internal/lang/golang"
	lkt "github.com/cameron/code-evaluator/internal/lang/kotlin"
	lrust "github.com/cameron/code-evaluator/internal/lang/rust"
	lts "github.com/cameron/code-evaluator/internal/lang/typescript"
	"github.com/cameron/code-evaluator/internal/rules"
	"github.com/cameron/code-evaluator/internal/rules/catalog"
	"github.com/cameron/code-evaluator/internal/rules/csharp"
	"github.com/cameron/code-evaluator/internal/rules/golang"
	"github.com/cameron/code-evaluator/internal/rules/kotlin"
	"github.com/cameron/code-evaluator/internal/rules/rulestest"
	"github.com/cameron/code-evaluator/internal/rules/rust"
	"github.com/cameron/code-evaluator/internal/rules/typescript"
)

func TestCommentedOutCodeTypeScript(t *testing.T) {
	fs := rulestest.Run(t, lts.New(), typescript.Register, catalog.CommentedOutCode, map[string]string{"src/a.ts": `// Sum adds two numbers.
//
//   sum(1, 2) // 3
export function sum(a: number, b: number): number {
  // TODO: restore once the API is back
  // const x = compute(a);
  // if (x > 0) { return x; }
  // increment the total
  // Note: this (sadly) fails
  // TODO: fix(x)
  // see https://example.com/a(b)
  // Retry (once) when idle
  /* oldCall(a, b); */
  /** @example sum(1, 2) */
  // Completes tasks on its seeded target
  // (orders/eu/seeded-target);
  // rerun only on a fresh seed.
  // console.error("could not load the user from the store", err);
  // old approach, kept for reference:
  //
  // total = load();
  return a + b; // return a - b;
}
`})
	// The last group holds two runs of code around a line of prose: one
	// finding, at the first.
	wantFindings(t, fs, "2 lines of commented-out code (`const x = compute(a);`)", "a line of commented-out code (`oldCall(a, b);`)",
		"2 lines of commented-out code (`console.error(\"could not load the user from the store\", err);`)")
	if len(fs) == 3 && (fs[0].Line != 6 || fs[2].Line != 18) {
		t.Errorf("lines: %d, %d", fs[0].Line, fs[2].Line)
	}
}

func TestCommentedOutCodeOtherLanguages(t *testing.T) {
	for _, c := range []struct {
		name string
		ad   rulestest.Adapter
		reg  func(*rules.Registry) error
		path string
		src  string
		want []string
	}{
		{"go", lgo.New(), golang.Register, "p/p.go", `// Package p sums. Use it from a test:
//
//	clock := p.NewClock(time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC))
//	total := p.Sum(1, 2) // three
package p

//go:generate stringer -type=Kind

// Sum adds.
//
//	sum(1, 2)
func Sum(a, b int) int {
	// x := compute(a)
	// if x > 0 {
	// 	return x
	// }
	// add the two numbers (in order)
	return a + b
}
`, []string{"4 lines of commented-out code (`x := compute(a)`)"}},
		{"csharp", lcs.New(), csharp.Register, "P.cs", `class P {
    /// <summary>Calls Foo() first.</summary>
    int F(int a) {
        // var x = Compute(a);
        // See Foo() for details
        return a;
    }

    // [Fact]
    // public void Old()
    // {
    //     var a = 1;

    //     Assert.Equal(1, a);
    // }
}
`, []string{"a line of commented-out code (`var x = Compute(a);`)", "6 lines of commented-out code (`[Fact]`)"}},
		{"kotlin", lkt.New(), kotlin.Register, "src/main/kotlin/p/P.kt", `package p

/** Calls foo() first. */
fun f(a: Int): Int {
    // val x = compute(a)
    // if (x > 0) return x
    // check this value
    // A scrim over whatever is on screen; a tap outside closes it
    // normalizeAddress reduces what the person typed to the origin
    // (` + "`http://192.168.1.20:3080`" + `), the form every connection uses.
    return a
}
`, []string{"2 lines of commented-out code (`val x = compute(a)`)"}},
		{"rust", lrust.New(), rust.Register, "src/lib.rs", `//! Crate docs: call foo() first.

/// let x = 1;
pub fn f(a: i32) -> i32 {
    // let x = compute(a);
    // the answer (always)
    a
}
`, []string{"a line of commented-out code (`let x = compute(a);`)"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			wantFindings(t, rulestest.Run(t, c.ad, c.reg, catalog.CommentedOutCode, map[string]string{c.path: c.src}), c.want...)
		})
	}
}
