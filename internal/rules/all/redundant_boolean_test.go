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

func TestRedundantBoolean(t *testing.T) {
	for _, c := range []struct {
		name string
		ad   rulestest.Adapter
		reg  func(*rules.Registry) error
		path string
		src  string
		want []string
	}{
		{"go", lgo.New(), golang.Register, "p/p.go", `package p

func a(n int) bool {
	if n > 0 {
		return true
	} else {
		return false
	}
}

func b(n int) bool {
	if n > 0 && n < 9 {
		return false
	}
	return true
}

func c(m map[string]any) bool { return m["ok"] == true }

func g(n int) bool {
	if n < 0 {
		return false
	}
	if n > 9 {
		return false
	}
	return true
}

func d(n int) (bool, error) {
	if n > 0 {
		return true, nil
	}
	return false, nil
}

func e(n int) bool {
	if n > 0 {
		return true
	} else if n < -5 {
		return true
	}
	return false
}

func f(n int) bool {
	if v := n * 2; v > 0 {
		return true
	}
	return false
}
`, []string{"`if n > 0` returns true, otherwise false: return the condition itself (`return n > 0`)",
			"`if n > 0 && n < 9` returns false and the next statement returns true: return the condition itself (`return !(n > 0 && n < 9)`)"}},
		{"typescript", lts.New(), typescript.Register, "src/p.ts", `export function a(n: number) { if (n > 0) return true; else return false; }
export function b(xs: string[]) { if (xs.length) { return false; } return true; }
export const c = (s: string | undefined) => s ? true : false;
export const d = (s: boolean | undefined) => s === true;
export const e = (n: number) => n > 0 ? true : n;
`, []string{"`if n > 0` returns true, otherwise false: return the condition itself (`return n > 0`)",
			"`if xs.length` returns false and the next statement returns true: return the condition itself (`return !xs.length`)",
			"`s ? true : false` is the condition itself: write `s` (`Boolean(s)` if it is not a boolean)"}},
		{"csharp", lcs.New(), csharp.Register, "P.cs", `class P {
    bool A(int n) { if (n > 0) { return false; } else { return true; } }
    bool B(bool? s) => s == true;
    bool C(int n) => n > 0 ? false : true;
}
`, []string{"`if n > 0` returns false, otherwise true: return the condition itself (`return !(n > 0)`)", "`n > 0 ? false : true` is the condition itself: write `!(n > 0)`"}},
		{"kotlin", lkt.New(), kotlin.Register, "src/main/kotlin/p/P.kt", `package p

fun a(n: Int): Boolean = if (n > 0) true else false

fun b(n: Int): Boolean {
    if (n > 0) {
        return true
    }
    return false
}

fun c(s: Boolean?): Boolean = s == true
`, []string{"`if n > 0` gives true, otherwise false: the if is the condition itself (`n > 0`)", "`if n > 0` returns true and the next statement returns false"}},
		{"rust", lrust.New(), rust.Register, "src/lib.rs", `pub fn a(n: i32) -> bool { if n > 0 { true } else { false } }

pub fn b(n: i32) -> bool {
    if n > 0 {
        return true;
    }
    false
}

pub fn c(ok: bool) -> bool { ok == true }

pub fn e(v: &serde_json::Value) -> bool { v["draft"] != true }

pub fn d(o: Option<i32>) -> bool { if let Some(_) = o { true } else { false } }
`, []string{"`if n > 0` gives true, otherwise false: the if is the condition itself (`n > 0`)", "`if n > 0` returns true and the next statement returns false", "`ok == true` compares with a boolean literal: write `ok`"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			wantFindings(t, rulestest.Run(t, c.ad, c.reg, catalog.RedundantBoolean, map[string]string{c.path: c.src}), c.want...)
		})
	}
}
