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

func TestIdenticalBranches(t *testing.T) {
	for _, c := range []struct {
		name string
		ad   rulestest.Adapter
		reg  func(*rules.Registry) error
		path string
		src  string
		want []string
	}{
		{"go", lgo.New(), golang.Register, "p/p.go", `package p

func a(n int) {
	if n > 0 {
		x()
		y() // same
	} else if n < -3 {
		z()
	} else {
		x()
		y()
	}
	if n > 0 {
		x()
	} else {
		x()
	}
	if n > 0 {
		x()
	} else if n < 0 {
		x()
	}
	switch n {
	case 1:
		x()
		y()
	case 2:
		z()
	case 3:
		x()
		y()
	case 4:
		x()
		y()
		fallthrough
	default:
		x()
		y()
	}
	switch v := q.(type) {
	case int:
		w(v)
		w(v)
	case string:
		w(v)
		w(v)
	}
}
`, []string{"this branch of the if/else chain does the same as the one at line 4 (2 statements)",
			"every branch of this if/else chain does the same thing", "this branch of the switch does the same as the one at line 24 (2 statements)",
			"this branch of the switch does the same as the one at line 24 (2 statements)"}},
		{"typescript", lts.New(), typescript.Register, "src/p.ts", `export function a(n: number) {
  const v = n > 0 ? load(n) : load(n);
  switch (n) {
    case 1:
      x(); y();
      break;
    case 2: {
      x(); y();
      break;
    }
    case 3:
      x(); y();
    case 4:
      z();
  }
}
`, []string{"both branches of the ternary are `load(n)`", "this branch of the switch does the same as the one at line 4 (2 statements)"}},
		{"csharp", lcs.New(), csharp.Register, "P.cs", `class P {
    void A(object o, int n) {
        switch (o) {
            case 1: X(); Y(); break;
            case 2: X(); Y(); break;
            case int i: X(); Y(); break;
        }
        var s = n > 0 ? "a" : "a";
    }
}
`, []string{"this branch of the switch does the same as the one at line 4", "both branches of the ternary are `\"a\"`"}},
		{"kotlin", lkt.New(), kotlin.Register, "src/main/kotlin/p/P.kt", `package p

fun a(o: Any) {
    when (o) {
        1 -> { x(); y() }
        2 -> { x(); y() }
        is String -> { x(); y() }
        else -> z()
    }
    val k = when (o) {
        1 -> "one"
        else -> "one"
    }
}
`, []string{"this branch of the when does the same as the one at line 5", "every branch of this when does the same thing"}},
		{"rust", lrust.New(), rust.Register, "src/lib.rs", `pub fn a(o: Option<i32>) {
    match o {
        Some(1) => { x(); y(); }
        None => { x(); y(); }
        Some(n) => { x(); y(); }
        _ => z(),
    }
    if o.is_some() { 1 } else { 1 };
}
`, []string{"this branch of the match does the same as the one at line 3", "every branch of this if/else chain does the same thing"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			wantFindings(t, rulestest.Run(t, c.ad, c.reg, catalog.IdenticalBranches, map[string]string{c.path: c.src}), c.want...)
		})
	}
}
