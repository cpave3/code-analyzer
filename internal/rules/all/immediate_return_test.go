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

func TestImmediateReturn(t *testing.T) {
	for _, c := range []struct {
		name string
		ad   rulestest.Adapter
		reg  func(*rules.Registry) error
		path string
		src  string
		want []string
	}{
		{"go", lgo.New(), golang.Register, "p/p.go", `package p

func a(n int) int {
	r := n * 2
	return r
}

func b(n int) int {
	var r = n * 2
	return r
}

func c(n int) (int, error) {
	r, err := f(n)
	return r, err
}

func d(n int) int {
	var r int64 = int64(n)
	return int(r)
}

func e(n int) int {
	r := n * 2
	log(r)
	return r
}
`, []string{"`r` is returned right after it is assigned: return `n * 2` directly", "`r` is returned right after it is assigned: return `n * 2` directly"}},
		{"typescript", lts.New(), typescript.Register, "src/p.ts", `export async function a(n: number) {
  const result = await load(n);
  return result;
}
export function b(n: number): Shape {
  const shape: Shape = { n };
  return shape;
}
export function c(msg: string) {
  const err = new Error(msg);
  throw err;
}
export function d() {
  using res = open();
  return res;
}
`, []string{"`result` is returned right after it is assigned: return `await load(n)` directly", "`err` is thrown right after it is assigned: throw `new Error(msg)` directly"}},
		{"csharp", lcs.New(), csharp.Register, "P.cs", `class P {
    int A(int n) { var r = n * 2; return r; }
    IEnumerable<int> B(List<int> xs) { IEnumerable<int> r = xs; return r; }
    Stream C() { using var s = Open(); return s; }
}
`, []string{"`r` is returned right after it is assigned: return `n * 2` directly"}},
		{"kotlin", lkt.New(), kotlin.Register, "src/main/kotlin/p/P.kt", `package p

fun a(n: Int): Int {
    val r = n * 2
    return r
}

fun b(n: Int): Long {
    val r: Long = n.toLong()
    return r
}
`, []string{"`r` is returned right after it is assigned: return `n * 2` directly"}},
		{"rust", lrust.New(), rust.Register, "src/lib.rs", `pub fn a(n: i32) -> i32 {
    let r = n * 2;
    r
}

pub fn b(n: i32) -> i32 {
    let r = n * 2;
    return r;
}

pub fn c(n: i32) -> i64 {
    let r: i64 = n.into();
    r
}
`, []string{"`r` is the block's value right after it is assigned: end the block with `n * 2` directly", "`r` is returned right after it is assigned: return `n * 2` directly"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			wantFindings(t, rulestest.Run(t, c.ad, c.reg, catalog.ImmediateReturn, map[string]string{c.path: c.src}), c.want...)
		})
	}
}
