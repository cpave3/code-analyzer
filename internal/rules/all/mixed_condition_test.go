package all

import (
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/config"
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

// The two shapes the rule was asked for, in each language: a flat run of
// one operator passes however long it is; a run with groups of the other
// operator nested in it is reported. Ordinary guards (one nested group,
// or two side by side) pass too.
var mixedCases = []struct {
	lang     rulestest.Adapter
	register func(*rules.Registry) error
	path     string
	src      string
	symbol   string
}{
	{lgo.New(), golang.Register, "p/p.go", `package p

func flat(a, b, c, d, e bool) bool { return a || b || c || d || e }

func guard(a, b, c bool) bool { return a && (b || c) }

func sides(l, r, t, b bool) bool { return (l || r) && (t || b) }

func mixed(a, b1, b2, b3, c1, c2, d, f1, f2, f3 bool) bool {
	return a || (b1 && b2 && b3) || (c1 && c2) || d || (f1 && f2 && f3)
}
`, "mixed"},
	{lts.New(), typescript.Register, "src/p.ts", `export const flat = (a: boolean, b: boolean, c: boolean, d: boolean, e: boolean) => a || b || c || d || e;

export function guard(a: boolean, b: boolean, c: boolean) { return a && (b || c); }

export function sides(l: boolean, r: boolean, t: boolean, b: boolean) { return (l || r) && (t || b); }

export function mixed(a: boolean, b1: boolean, b2: boolean, b3: boolean, c1: boolean, c2: boolean, d: boolean, f1: boolean, f2: boolean, f3: boolean) {
  return a || (b1 && b2 && b3) || (c1 && c2) || d || (f1 && f2 && f3);
}
`, "mixed"},
	{lcs.New(), csharp.Register, "P.cs", `class P {
    bool Flat(bool a, bool b, bool c, bool d, bool e) => a || b || c || d || e;

    bool Guard(bool a, bool b, bool c) => a && (b || c);

    bool Sides(bool l, bool r, bool t, bool b) => (l || r) && (t || b);

    bool Mixed(bool a, bool b1, bool b2, bool b3, bool c1, bool c2, bool d, bool f1, bool f2, bool f3) =>
        a || (b1 && b2 && b3) || (c1 && c2) || d || (f1 && f2 && f3);
}
`, "P.Mixed"},
	{lkt.New(), kotlin.Register, "src/main/kotlin/p/P.kt", `package p

fun flat(a: Boolean, b: Boolean, c: Boolean, d: Boolean, e: Boolean) = a || b || c || d || e

fun guard(a: Boolean, b: Boolean, c: Boolean) = a && (b || c)

fun sides(l: Boolean, r: Boolean, t: Boolean, b: Boolean) = (l || r) && (t || b)

fun mixed(a: Boolean, b1: Boolean, b2: Boolean, b3: Boolean, c1: Boolean, c2: Boolean, d: Boolean, f1: Boolean, f2: Boolean, f3: Boolean): Boolean {
    return a || (b1 && b2 && b3) || (c1 && c2) || d || (f1 && f2 && f3)
}
`, "mixed"},
	{lrust.New(), rust.Register, "src/lib.rs", `pub fn flat(a: bool, b: bool, c: bool, d: bool, e: bool) -> bool { a || b || c || d || e }

pub fn guard(a: bool, b: bool, c: bool) -> bool { a && (b || c) }

pub fn sides(l: bool, r: bool, t: bool, b: bool) -> bool { (l || r) && (t || b) }

pub fn mixed(a: bool, b1: bool, b2: bool, b3: bool, c1: bool, c2: bool, d: bool, f1: bool, f2: bool, f3: bool) -> bool {
    a || (b1 && b2 && b3) || (c1 && c2) || d || (f1 && f2 && f3)
}
`, "mixed"},
}

func TestMixedConditionEveryLanguage(t *testing.T) {
	for _, c := range mixedCases {
		t.Run(c.lang.ID(), func(t *testing.T) {
			fs := rulestest.Run(t, c.lang, c.register, catalog.MixedCondition, map[string]string{c.path: c.src})
			if len(fs) != 1 {
				t.Fatalf("want one finding (mixed), got:\n%s", strings.Join(rulestest.Summary(fs), "\n"))
			}
			f := fs[0]
			if f.Symbol != c.symbol || f.Severity != rules.Advisory {
				t.Errorf("finding in %q (%s), want %q (advisory)", f.Symbol, f.Severity, c.symbol)
			}
			for _, want := range []string{"alternates `||` and `&&` 2 levels deep, with 3 nested group(s) and 10 operands",
				"`(b1 && b2 && b3)`, `(c1 && c2)`, `(f1 && f2 && f3)`", "Give each group a name"} {
				if !strings.Contains(f.Message, want) {
					t.Errorf("message lacks %q:\n%s", want, f.Message)
				}
			}
		})
	}
}

// The case that prompted the rule: an EF-style LINQ predicate (identifiers
// renamed, shape kept).
const linqPredicate = `using System;
using System.Linq;

static class OrderQueries {
    internal static IQueryable<OrderRow> SelectOpenOrders(IQueryable<Order> query) =>
        query
            .Where(order => !order.IsShipped
                        && !order.IsHeld
                        && (!order.ReleasedUtc.IsDefined() || order.ReleasedUtc == null)
                        && (!order.PromisedUtc.IsDefined()
                            || order.PromisedUtc == null
                            || order.PromisedUtc.StartsWith(DraftDatePrefix, StringComparison.Ordinal))
                        && (!order.Deadline.IsDefined()
                            || order.Deadline == null
                            || (order.Deadline.Kind == DeadlineKind.Relative
                                && (order.Deadline.Anchor == DeadlineAnchor.Released
                                    || order.Deadline.Anchor == DeadlineAnchor.Paid))
                            || (order.Deadline.Kind == DeadlineKind.Rule
                                && order.Deadline.Rule == ShippingRule.CourierPickup)))
            .Select(order => new OrderRow(order.Id));

    static bool Visible(Order order) => order.IsListed && (order.IsPublic || order.Owner == Current);

    static bool Valid(Order o) => o.Total is null or < 0 || o.Lines.Count == 0;
}
`

func TestMixedConditionLinqPredicate(t *testing.T) {
	fs := rulestest.Run(t, lcs.New(), csharp.Register, catalog.MixedCondition, map[string]string{"OrderQueries.cs": linqPredicate})
	if len(fs) != 1 {
		t.Fatalf("want one finding, got:\n%s", strings.Join(rulestest.Summary(fs), "\n"))
	}
	f := fs[0]
	if f.Line != 7 || f.Symbol != "OrderQueries.SelectOpenOrders" {
		t.Errorf("finding at line %d in %q", f.Line, f.Symbol)
	}
	for _, want := range []string{
		"alternates `&&` and `||` 4 levels deep, with 6 nested group(s) and 14 operands",
		"the groups to name: `(!order.ReleasedUtc.IsDefined() || order.ReleasedUtc == null)`, `(!order.PromisedUtc.IsDefined()",
		"predicate of `.Where(...)`", "chained `.Where(...)` calls", "`Expression<Func<T, bool>>`",
	} {
		if !strings.Contains(f.Message, want) {
			t.Errorf("message lacks %q:\n%s", want, f.Message)
		}
	}
	if strings.Contains(f.Message, "a local boolean") {
		t.Errorf("a LINQ predicate gets expression-safe advice only:\n%s", f.Message)
	}
	if strings.Contains(f.Message, "no parentheses") {
		t.Errorf("every group is parenthesized:\n%s", f.Message)
	}
}

func TestMixedConditionShapes(t *testing.T) {
	for _, c := range []struct {
		name, expr string
		depth      int // 0: not reported
		bare       bool
	}{
		{"negated dual is flat", "a && !(b || c) && !(d || e) && f", 0, false},
		{"negated same operator nests", "a && !(b && c) && !(d && e) && !(f && g)", 2, false},
		{"three levels", "a || (b && (c || d))", 3, false},
		{"precedence without parentheses", "a && b || c && d || e && f", 2, true},
		{"parentheses change nothing", "((a)) && (((b && c)))", 0, false},
		{"lambda inside an operand is its own condition", "a && Any(x => x.p || (x.q && x.r) || (x.s && x.t) || (x.u && x.v))", 2, false},
		{"range checks are operands", "b == '_' || (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')", 0, false},
		{"bare range checks are operands", "r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '-'", 0, false},
		{"a range bound from one side is not a range", "(x > 0 && x > y) || (a && b) || (c && d)", 2, false},
		{"a range of two different values is not a range", "(x >= 0 && y <= 9) || (a && b) || (c && d)", 2, false},
		{"a range beside other operands is still a group", "(i == 0 && c >= 48 && c <= 57) || (a && b) || (d && e)", 2, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := "class P { bool F() => " + c.expr + "; }\n"
			fs := rulestest.Run(t, lcs.New(), csharp.Register, catalog.MixedCondition, map[string]string{"P.cs": src})
			if c.depth == 0 {
				if len(fs) != 0 {
					t.Errorf("reported:\n%s", strings.Join(rulestest.Summary(fs), "\n"))
				}
				return
			}
			if len(fs) != 1 {
				t.Fatalf("want one finding, got:\n%s", strings.Join(rulestest.Summary(fs), "\n"))
			}
			if want := " " + string(rune('0'+c.depth)) + " levels deep"; !strings.Contains(fs[0].Message, want) {
				t.Errorf("message lacks %q:\n%s", want, fs[0].Message)
			}
			if got := strings.Contains(fs[0].Message, "no parentheses"); got != c.bare {
				t.Errorf("bare = %v, want %v:\n%s", got, c.bare, fs[0].Message)
			}
		})
	}
}

func TestMixedConditionLimits(t *testing.T) {
	src := "class P { bool F() => a || (b && c) || (d && e); bool G() => a && (b || (c && d)); }\n"
	run := func(limits config.MixedCondition) int {
		cfg := config.Default()
		cfg.Defects.MixedCondition = limits
		return len(rulestest.Check(t, lcs.New(), csharp.Register, catalog.MixedCondition, map[string]string{"P.cs": src}, cfg).Findings())
	}
	if n := run(config.MixedCondition{}); n != 1 { // G: 3 levels; F: 2 groups
		t.Errorf("defaults: %d findings, want 1", n)
	}
	if n := run(config.MixedCondition{MaxNested: 1}); n != 2 {
		t.Errorf("maxNested 1: %d findings, want 2", n)
	}
	if n := run(config.MixedCondition{MaxDepth: 3}); n != 0 {
		t.Errorf("maxDepth 3: %d findings, want 0", n)
	}
}

// A guard around one big group is named from inside it: the groups listed
// are the parts to name, not the whole right-hand side.
func TestMixedConditionNamesTheInnerGroups(t *testing.T) {
	src := "class P { bool F() => n == 3 && ((get && s == \"json\") || (post && (s == \"start\" || s == \"resize\"))); }\n"
	fs := rulestest.Run(t, lcs.New(), csharp.Register, catalog.MixedCondition, map[string]string{"P.cs": src})
	if len(fs) != 1 {
		t.Fatalf("want one finding, got:\n%s", strings.Join(rulestest.Summary(fs), "\n"))
	}
	if want := "the groups to name: `(get && s == \"json\")`, `(post && (s == \"start\" || s == \"resize\"))`."; !strings.Contains(fs[0].Message, want) {
		t.Errorf("message lacks %q:\n%s", want, fs[0].Message)
	}
}
