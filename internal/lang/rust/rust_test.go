package rust

import (
	"slices"
	"sort"
	"testing"

	"github.com/cameron/code-evaluator/internal/model"
)

const src = `//! Inventory helpers.
use std::collections::{HashMap, hash_map::Entry as Slot};
use crate::store::Db;
pub(crate) use self::inner::Thing;
mod store;
#[path = "alt/io.rs"]
mod io;

/// Sums the positive items.
pub fn sum_positive(items: &[i32]) -> i32 {
    let mut total = 0;
    for x in items {
        if *x > 0 {
            total += x;
        } else if *x == 0 {
            continue;
        } else {
            break;
        }
    }
    total
}

fn classify(n: i32, flag: bool, other: bool) -> &'static str {
    match n {
        0 => "zero",
        x if x < 0 && flag || other => "neg",
        _ => {
            if flag { "f" } else { "g" }
        }
    }
}

fn search(grid: &[Vec<i32>], target: i32) -> Option<(usize, usize)> {
    let found = |v: i32| v == target;
    'rows: for (i, row) in grid.iter().enumerate() {
        for (j, &v) in row.iter().enumerate() {
            if found(v) {
                return Some((i, j));
            }
            if v < 0 {
                continue 'rows;
            }
        }
    }
    None
}

fn apply(xs: Vec<i32>) -> Vec<i32> {
    xs.into_iter().map(|x| {
        if x > 0 { x } else { -x }
    }).collect()
}

fn drain(stack: &mut Vec<u32>, depth: u32) -> Result<u32, String> {
    let Some(top) = stack.pop() else {
        return Err("empty".into());
    };
    let n = parse(top)?;
    while let Some(x) = stack.pop() {
        loop {
            if x > n { break; }
        }
    }
    if depth > 0 {
        return drain(stack, depth - 1);
    }
    Ok(n)
}

fn outer(v: u8) -> u8 {
    fn inner(x: u8) -> u8 { if x > 1 { 1 } else { 0 } }
    assert!(v > 0 && v < 9 || v == 100, "bad {v}");
    inner(v)
}

pub struct Stock { pub count: u32, name: String }
enum Kind { A, B(u8) }
pub trait Store { fn get(&self, k: &str) -> u32; fn has(&self, k: &str) -> bool { self.get(k) > 0 } }
type Map = HashMap<String, u32>;
const LIMIT: u32 = 10;

impl Stock {
    pub fn new(name: String) -> Self { Stock { count: 0, name } }
    fn bump(&mut self, by: u32, again: bool) { self.count += by; }
    fn typed(self: &Self) -> u32 { self.count }
}

impl Store for Stock {
    fn get(&self, _k: &str) -> u32 { self.count }
}

impl<T: Clone> From<Vec<T>> for Stock {
    fn from(v: Vec<T>) -> Self { Stock::new(format!("{}", v.len())) }
}

mod inner {
    pub struct Thing;
    pub fn make() -> Thing { super::helper(); Thing }
}

fn helper() {}

#[cfg(test)]
mod tests {
    use super::*;
    fn only_tests() -> u32 { sum_positive(&[1]) as u32 }
    #[test]
    fn sums() { assert_eq!(sum_positive(&[1, -2]), 1); }
}

#[test]
fn loose_test() { only_in_test(); }
`

func parse(t *testing.T) *model.ParsedFile {
	t.Helper()
	pf, err := New().Parse([]byte(src))
	if err != nil || len(pf.ParseErrors) > 0 {
		t.Fatalf("parse: %v %+v", err, pf.ParseErrors)
	}
	return pf
}

func symbols(pf *model.ParsedFile) map[string]model.Symbol {
	out := map[string]model.Symbol{}
	for _, s := range pf.Symbols {
		out[s.DisplayName()] = s
	}
	return out
}

func names(m map[string]model.Symbol) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func TestSymbols(t *testing.T) {
	syms := symbols(parse(t))
	want := []string{"<Stock as From<Vec<T>>>.from", "<Stock as Store>.get", "Kind", "Map", "Stock", "Stock.bump", "Stock.new", "Stock.typed",
		"Store", "Store.has", "apply", "classify", "drain", "helper", "inner.Thing", "inner.make", "outer", "search", "sum_positive"}
	if got := names(syms); !slices.Equal(got, want) {
		t.Errorf("symbols\n got %v\nwant %v", got, want)
	}
	for name, exported := range map[string]bool{"sum_positive": true, "classify": false, "Stock": true, "Kind": false, "Stock.new": true,
		"Stock.bump": false, "<Stock as Store>.get": true, "Store.has": true, "inner.make": true} {
		if syms[name].Exported != exported {
			t.Errorf("%s exported = %v, want %v", name, syms[name].Exported, exported)
		}
	}
	if s := syms["Stock.bump"]; s.Kind != model.KindMethod || s.Container != "Stock" {
		t.Errorf("Stock.bump: %+v", s)
	}
	if s := syms["Store"]; s.Kind != model.KindType || s.Signature != "trait" || s.Metrics != nil {
		t.Errorf("Store: %+v", s)
	}
	if s := syms["inner.make"]; s.Kind != model.KindFunction || s.Container != "inner" {
		t.Errorf("inner.make: %+v", s)
	}
}

// Cognitive values worked out by hand (SonarSource): see each function in
// src.
func TestCognitive(t *testing.T) {
	syms := symbols(parse(t))
	for name, want := range map[string]int{
		"sum_positive": 5,  // for 1, if 2 (nesting 1), else if 1, else 1
		"classify":     6,  // match 1, && 1, || 1, if 2 (nesting 1), else 1
		"search":       10, // for 1, for 2, if 3, if 3, continue 'rows 1; the closure adds nothing
		"apply":        3,  // closure nesting 1: if 2, else 1
		"drain":        9,  // let-else 1, ? 0, while let 1, loop 2, if 3, if 1, recursion 1
		"outer":        3,  // nested fn nesting 1: if 2, else 1; assert!'s && and || are a token tree
		"Stock.new":    0,
		"Store.has":    0,
	} {
		s, ok := syms[name]
		if !ok || s.Metrics == nil {
			t.Errorf("%s: no metrics", name)
			continue
		}
		if s.Metrics.Cognitive != want {
			t.Errorf("%s cognitive = %d, want %d", name, s.Metrics.Cognitive, want)
		}
	}
}

func TestDecisionsAndNesting(t *testing.T) {
	syms := symbols(parse(t))
	// drain: let-else, ?, while, if, if = 5 (loop is not a decision)
	if m := syms["drain"].Metrics; m.Decisions != 5 || m.Cyclomatic != 6 || m.MaxNesting != 3 {
		t.Errorf("drain metrics %+v, want 5 decisions, nesting 3 (while > loop > if)", m)
	}
	// classify: arms 0 and the guarded x (not the bare _), &&, ||, if = 5
	if m := syms["classify"].Metrics; m.Decisions != 5 {
		t.Errorf("classify decisions %d, want 5", m.Decisions)
	}
	// sum_positive: else-if does not nest deeper than its if
	if m := syms["sum_positive"].Metrics; m.MaxNesting != 2 {
		t.Errorf("sum_positive nesting %d, want 2", m.MaxNesting)
	}
}

func TestParams(t *testing.T) {
	syms := symbols(parse(t))
	for name, want := range map[string]int{"classify": 3, "Stock.bump": 2, "Stock.typed": 0, "<Stock as Store>.get": 1, "helper": 0, "drain": 2} {
		if got := syms[name].Metrics.Params; got != want {
			t.Errorf("%s params = %d, want %d", name, got, want)
		}
	}
}

func TestTestCodeLeftOut(t *testing.T) {
	pf := parse(t)
	syms := symbols(pf)
	for _, name := range []string{"tests.only_tests", "tests.sums", "loose_test"} {
		if _, ok := syms[name]; ok {
			t.Errorf("test code %s is a symbol", name)
		}
	}
	if pf.Refs["only_in_test"] > 0 || pf.Refs["assert_eq"] > 0 {
		t.Errorf("test code counted as references: %v", pf.Refs)
	}
}

func TestReferences(t *testing.T) {
	pf := parse(t)
	for _, ref := range []string{"helper", "Stock.new", "xs.into_iter", "stack.pop", "Db", "store.Db", "parse", "v", "Thing"} {
		if pf.Refs[ref] == 0 {
			t.Errorf("missing reference %q", ref)
		}
	}
	// declaration names are not references
	if pf.Refs["classify"] != 0 || pf.Refs["LIMIT"] != 0 {
		t.Errorf("declaration counted as a reference: classify %d LIMIT %d", pf.Refs["classify"], pf.Refs["LIMIT"])
	}
}

func TestImports(t *testing.T) {
	pf := parse(t)
	var got []string
	for _, imp := range pf.Imports {
		got = append(got, imp.Name+" | "+imp.Path)
	}
	for w, present := range map[string]bool{
		"use | std::collections::HashMap": true, "use as Slot | std::collections::hash_map::Entry": true, "use | crate::store::Db": true,
		"pub(crate) use | self::inner::Thing": true, "mod | self::store": true, "mod path=alt/io.rs | self::io": true, "mod inline | self::inner": true,
		// super::helper inside inline module inner is the file's own helper
		"path | self::helper": true,
		// a type's associated function is not a module path; test code adds none
		"path | Stock::new": false, "use | super::*": false,
	} {
		if slices.Contains(got, w) != present {
			t.Errorf("import %q present = %v, want %v; have %v", w, !present, present, got)
		}
	}
}

func TestIsTestPath(t *testing.T) {
	a := New()
	for p, want := range map[string]bool{
		"tests/api.rs": true, "crates/x/tests/it/main.rs": true, "benches/b.rs": true, "src/parser_test.rs": true,
		"src/tests.rs": true, "src/lib.rs": false, "src/testing.rs": false, "src/attest.rs": false, "examples/demo.rs": false,
	} {
		if a.IsTestPath(p) != want {
			t.Errorf("IsTestPath(%q) = %v", p, !want)
		}
	}
	if a.PackageOf("src/store/db.rs") != "src/store/db.rs" {
		t.Error("PackageOf is the module file")
	}
}

func TestFingerprints(t *testing.T) {
	a, err := New().Parse([]byte("fn a(x: u32) -> u32 { // one\n if x > 1 { x * 2 } else { 0 } }\n"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := New().Parse([]byte("fn b(y: u32) -> u32 {\n    if y > 7 { y * 2 } else { 0 }\n}\n"))
	c, _ := New().Parse([]byte("fn c(x: u32) -> u32 { if x > 1 { x * 2 } else { 0 } }"))
	sa, sb, sc := a.Symbols[0], b.Symbols[0], c.Symbols[0]
	if sa.StructFP != sb.StructFP || sa.ExactFP == sb.ExactFP {
		t.Errorf("renamed copy: struct equal %v, exact differs %v", sa.StructFP == sb.StructFP, sa.ExactFP != sb.ExactFP)
	}
	if sa.ExactFP != sc.ExactFP {
		t.Error("comments and layout change the exact fingerprint")
	}
}

func TestGenerated(t *testing.T) {
	pf, _ := New().Parse([]byte("// This file is @generated by prost-build.\npub struct X;\n"))
	if !pf.Generated {
		t.Error("prost header not recognised as generated")
	}
}

// cfg variants of one item keep distinct identities: the predicate, or the
// occurrence number, joins the container; names stay as written.
func TestCfgVariants(t *testing.T) {
	pf, err := New().Parse([]byte(`pub struct N;
#[cfg(not(feature = "big"))]
impl N { pub fn unexpected(&self) -> u8 { 0 } }
#[cfg(feature = "big")]
impl N { pub fn unexpected(&self) -> u8 { 1 } }
fn twice() {}
fn twice() {}
`))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range pf.Symbols {
		if s.Metrics != nil {
			got = append(got, s.DisplayName()+" "+s.Name)
		}
	}
	want := []string{`N[cfg(not(feature = "big"))].unexpected unexpected`, `N[cfg(feature = "big")].unexpected unexpected`, "twice twice", "[#2].twice twice"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}
