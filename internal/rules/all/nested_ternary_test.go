package all

import (
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/config"
	lcs "github.com/cameron/code-evaluator/internal/lang/csharp"
	lts "github.com/cameron/code-evaluator/internal/lang/typescript"
	"github.com/cameron/code-evaluator/internal/rules/catalog"
	"github.com/cameron/code-evaluator/internal/rules/csharp"
	"github.com/cameron/code-evaluator/internal/rules/rulestest"
	"github.com/cameron/code-evaluator/internal/rules/typescript"
)

func TestNestedTernaryShapes(t *testing.T) {
	for _, c := range []struct {
		name, expr string
		want       string // "" when it passes
	}{
		{"the case that prompted it", `a ? b ? c : d ? e ? e : g : h : i`, "a ternary with 3 more nested in its condition or branches, 4 deep"},
		{"in the condition", `(a ? b : c) ? d : e`, "a ternary with 1 more nested"},
		{"in the true branch, parenthesized", `a ? (b ? c : d) : e`, "a ternary with 1 more nested"},
		{"a two-way else-if passes", `a ? x : b ? y : z`, ""},
		{"a three-way else-if", `a ? x : b ? y : c ? z : w`, "a chain of 3 ternaries"},
		{"a ternary inside a call in a branch is its own", `a ? f(b ? c : d) : e`, ""},
		{"a ternary inside a lambda in a branch is its own", `a ? xs.map(x => x ? 1 : 2) : e`, ""},
		{"one ternary passes", `a ? b : c`, ""},
		{"a chain on one value is a lookup", `s === "a" ? 1 : s === "b" ? 2 : "c" === s || s === "d" ? 3 : 4`, "a chain of 3 ternaries that each compare `s`: that is a lookup. Write it as a lookup (an object or `Record`"},
		{"a chain on different things is not", `busy ? 1 : s === "b" ? 2 : s === "c" ? 3 : 4`, "a chain of 3 ternaries (a ? x : b ? y : z). When its cases"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fs := rulestest.Run(t, lts.New(), typescript.Register, catalog.NestedTernary, map[string]string{"src/p.ts": "export const v = " + c.expr + ";\n"})
			if c.want == "" {
				if len(fs) != 0 {
					t.Errorf("reported:\n%s", strings.Join(rulestest.Summary(fs), "\n"))
				}
				return
			}
			if len(fs) != 1 || !strings.Contains(fs[0].Message, c.want) {
				t.Errorf("want one finding with %q, got:\n%s", c.want, strings.Join(rulestest.Summary(fs), "\n"))
			}
		})
	}
}

func TestNestedTernaryCSharpAndJSX(t *testing.T) {
	fs := rulestest.Run(t, lcs.New(), csharp.Register, catalog.NestedTernary, map[string]string{"P.cs": `class P {
    string Label(bool a, bool b, bool d, bool e) => a ? b ? "c" : d ? e ? "e" : "g" : "h" : "i";
    string Kind(int n) => n < 0 ? "negative" : n == 0 ? "zero" : "positive";
}
`})
	if len(fs) != 1 || fs[0].Symbol != "P.Label" || !strings.Contains(fs[0].Message, "3 more nested") {
		t.Errorf("C#: want P.Label only, got:\n%s", strings.Join(rulestest.Summary(fs), "\n"))
	}
	fs = rulestest.Run(t, lcs.New(), csharp.Register, catalog.NestedTernary, map[string]string{"Q.cs": `class Q {
    string Tone(string s) => s == "running" ? "live" : s is "done" ? "done" : s == "error" ? "error" : "idle";
}
`})
	if len(fs) != 1 || !strings.Contains(fs[0].Message, "each compare `s`") || !strings.Contains(fs[0].Message, "`s switch { … }`") {
		t.Errorf("C#: a chain on one value is a switch expression:\n%s", strings.Join(rulestest.Summary(fs), "\n"))
	}
	fs = rulestest.Run(t, lts.New(), typescript.Register, catalog.NestedTernary, map[string]string{"src/V.tsx": `export function V({ a, b, c }: { a: boolean; b: boolean; c: boolean }) {
  return <div>{a ? <p>{b ? "one" : "two"}</p> : c ? <p>three</p> : null}</div>;
}
`})
	if len(fs) != 0 {
		t.Errorf("JSX: a ternary inside an element is its own, and a two-way else-if passes:\n%s", strings.Join(rulestest.Summary(fs), "\n"))
	}
}

func TestNestedTernaryMaxChain(t *testing.T) {
	src := map[string]string{"src/p.ts": "export const v = a ? x : b ? y : z;\nexport const w = a ? x : b ? y : c ? z : u;\n"}
	run := func(maxChain int) int {
		cfg := config.Default()
		cfg.Defects.NestedTernary.MaxChain = maxChain
		return len(rulestest.Check(t, lts.New(), typescript.Register, catalog.NestedTernary, src, cfg).Findings())
	}
	if n := run(0); n != 1 {
		t.Errorf("default: %d findings, want 1 (the three-way chain)", n)
	}
	if n := run(1); n != 2 {
		t.Errorf("maxChain 1: %d findings, want 2", n)
	}
	if n := run(3); n != 0 {
		t.Errorf("maxChain 3: %d findings, want 0", n)
	}
}
