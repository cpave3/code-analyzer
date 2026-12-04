// Package rust implements the defect rules for Rust on Tree-sitter syntax
// trees. Nothing is compiled, type-checked or macro-expanded.
//
// Not implemented for Rust (recorded in internal/rules/all): needless nil
// checks (Rust has no null; Option is matched by the compiler).
package rust

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	lrust "github.com/cameron/code-evaluator/internal/lang/rust"
	"github.com/cameron/code-evaluator/internal/model"
	"github.com/cameron/code-evaluator/internal/rules"
	"github.com/cameron/code-evaluator/internal/rules/catalog"
)

// Language is the adapter ID these implementations target.
const Language = "rust"

// Register adds the Rust implementations.
func Register(r *rules.Registry) error {
	impls := []rules.Impl{
		{Rule: catalog.UnusedImport, Check: unusedImport,
			Note: "use declarations (not pub use, globs or `as _`) whose name nothing in the file names, attributes and macro arguments included (a name after :: does not count); not a name of a primitive type (use std::str); a lower-case name (a module, function or macro) always, a capitalised one only when it resolves to a struct, enum, union or type alias of the workspace (an external capitalised name may be a trait imported for its methods)"},
		{Rule: catalog.UnusedVariable, FileLocal: true, Check: unusedVariable,
			Note: "`let name = ...` bindings in function bodies (not _-prefixed, not destructuring) whose name nothing else in the function names, inline format arguments ({name}) included"},
		{Rule: catalog.UnreachableCode, FileLocal: true, Check: unreachable,
			Note: "statements after return, break, continue, panic!, unreachable!, todo! or unimplemented! in the same block, unless either carries an attribute (#[cfg] alternatives); items and macro-generated code are not followed"},
		{Rule: catalog.UnusedPrivateFunction, Check: unusedPrivate,
			Note: "private free functions and inherent methods outside test code (no visibility modifier, not _-prefixed, not in a trait or trait impl, no attribute but doc/inline/cold/must_use/track_caller/lint levels/cfg, or a cfg_attr applying only those) whose name appears nowhere else in the repository's Rust, test code included (name-based)"},
		{Rule: catalog.UnusedExport, Check: unusedExport,
			Note: "pub(crate)/pub(super)/pub(in) free functions and inherent methods, and plain pub ones in files no library target reaches, whose name appears nowhere else in the repository's Rust; trait impls, main and attributed functions are skipped"},
		{Rule: catalog.EmptyHandler, FileLocal: true, Check: emptyHandler,
			Note: "a match arm `Err(_)`/`Err(e)` `=> {}` or `=> ()` (not one for a specific error such as Err(Kind::X)), and `if let Err(..) = x {}` with an empty block (advisory when it holds a comment); `x.ok();` as a statement discards a Result (advisory: name-based)"},
		{Rule: catalog.ErrorToSuccess, FileLocal: true, Check: errorToSuccess,
			Note: "a match arm `Err(..) =>` a constant (a literal, None, Ok(()), Default::default(), an empty vec!/String::new()), `.unwrap_or_else(|_| constant)`, and `.unwrap_or_default()` on parse(), env::var() or another call that returns a Result in std"},
		{Rule: catalog.LogAndContinue, FileLocal: true, Check: logAndContinue,
			Note: "`if let Err(e) = ...` blocks and `Err(e) =>` match arms that only log (print!/println!/eprint!/eprintln!/dbg!, the log and tracing macros, a log or logger value's methods) followed by more statements that do not return, break or panic, or that log then return a constant"},
		{Rule: catalog.UnresolvedImport, Check: unresolvedImport,
			Note: "`mod name;` without name.rs or name/mod.rs (or its #[path]) under a Cargo target's module tree, cfg-gated declarations left out; use paths through crate::, self:: or super:: whose module name is neither a child module nor any word of the module it should be in"},
		{Rule: catalog.UndeclaredDependency, Check: undeclaredDependency,
			Note: "a use declaration (or, in a file without glob imports, a path in code) whose first name (also of a bare `use some_crate;`) is no local module, item, import, std/core/alloc, own crate or dependency of the governing Cargo.toml (dev-dependencies count in tests, benches, examples and #[cfg(test)] code; build-dependencies in build scripts); edition 2015 crate-root paths are local"},
		{Rule: catalog.UnusedDependency, Check: unusedDependency,
			Note: "[dependencies] and [build-dependencies] entries of a package whose crate name no Rust file the package governs names as an identifier (paths, attributes, macros, extern crate); workspace-inherited dependencies included, [workspace.dependencies] alone not checked"},
		{Rule: catalog.TautologicalAssertion, FileLocal: true, Check: tautological,
			Note: "assert_eq!(a, a) and assert_eq!/assert_ne! of two literals with call-free identical arguments (compared as tokens), assert!(true) and debug_assert forms, in test files and #[cfg(test)]/#[test] code"},
		{Rule: catalog.LostAsyncAssertion, FileLocal: true, Check: lostAsync,
			Note: "in test code, a std::thread::spawn/tokio::spawn (or task::spawn) whose closure or async block asserts or panics, used as a statement so its JoinHandle is dropped: a failure there never reaches the test; scoped threads (thread::scope) are joined and not reported"},
		{Rule: catalog.SuppressionDirective, FileLocal: true, Check: suppressionDirective,
			Note: "#[allow(...)] and #[expect(...)] attributes and #![allow(...)] inner attributes (also inside #[cfg_attr(..., allow(...))]) with their lints and reason = \"...\": an inner attribute at the top of a file covers the whole file, an outer one its item or statement"},
		{Rule: catalog.RelaxedAnalysisConfig, Check: relaxedConfig,
			Note: "Cargo.toml [lints.*] and [workspace.lints.*] entries set to allow; clippy.toml/.clippy.toml thresholds raised above Clippy's defaults; -A/--allow/--cap-lints in .cargo/config(.toml) rustflags"},
		{Rule: catalog.RedundantBoolean, FileLocal: true, Check: func(c *rules.Context) { rules.RedundantBooleans(c, syntax) },
			Note: "if/else returning or giving true and false, an if returning one followed by `return` or a final expression of the other, and `x == true`/`x != false` comparisons (not of an index: serde_json Value compares with bool); if let is skipped"},
		{Rule: catalog.IdenticalBranches, FileLocal: true, Check: func(c *rules.Context) { rules.IdenticalBranches(c, syntax) },
			Note: "if/else chains and match arms (arms with a guard or a lower-case binding are not merged)"},
		{Rule: catalog.ImmediateReturn, FileLocal: true, Check: func(c *rules.Context) { rules.ImmediateReturns(c, syntax) },
			Note: "`let x = v;` (let mut; one name, no type, no else) followed by `return x` or by `x` as the block's last expression"},
		{Rule: catalog.LogAndRethrow, FileLocal: true, Check: logAndRethrow,
			Note: "`Err(e)` match arms and `if let Err(e)` blocks that only log (log/tracing macros, print macros, a log/logger value) and then return `Err(e)` or end with it"},
		{Rule: catalog.CommentedOutCode, FileLocal: true, Check: commentedOut,
			Note: "// and /* */ comments (doc comments ///, //! and /** */ excluded); tried as items, a function body and an impl body"},
		{Rule: catalog.ChangeNarration, FileLocal: true, Check: func(c *rules.Context) { rules.NarratingComments(c, symbol) },
			Note: "every // and /* */ comment, doc comments included"},
		{Rule: catalog.RestatesCode, FileLocal: true, Check: func(c *rules.Context) { rules.RestatingComments(c, blocks, symbol) },
			Note: "comments in function bodies above a one-line statement"},
		{Rule: catalog.MixedCondition, FileLocal: true, Check: func(c *rules.Context) { rules.MixedConditions(c, symbol, nil) },
			Note: "&& and || in binary expressions, parentheses and `!`, and let chains (`if let … && …`)"},
		{Rule: catalog.StubBody, FileLocal: true, Check: stubBody,
			Note: "functions and methods whose body is only todo!(), unimplemented!(), panic! with a not-implemented message, or a TODO/FIXME comment; unreachable!() is not a stub (it states the path cannot happen); test code skipped"},
		{Rule: catalog.UndeclaredKey, Check: undeclaredKey,
			Note: "std::env::var/var_os (also env::var after use std::env) and the env!/option_env! macros with a string literal key, outside tests and test code"},
	}
	for _, impl := range impls {
		impl.Language = Language
		if err := r.Implement(impl); err != nil {
			return err
		}
	}
	r.Prepare(Language, func(f *rules.File) { fileIdents(f); fileFuncs(f); fileKeyReads(f) })
	return nil
}

// blocks hold statements.
var blocks = map[string]bool{"block": true}

func symbol(f *rules.File, n *sitter.Node) string { return lrust.SymbolName(n, f.Source()) }

// testCode: a test file, or test code in a source file.
func testCode(f *rules.File, n *sitter.Node) bool {
	return f.Class == model.ClassTest || lrust.InTest(n, f.Source())
}

// macroName is a macro invocation's name without its path (log::warn is
// warn).
func macroName(f *rules.File, n *sitter.Node) string {
	if n == nil || n.Kind() != "macro_invocation" {
		return ""
	}
	name := f.Text(n.ChildByFieldName("macro"))
	if i := strings.LastIndex(name, "::"); i >= 0 {
		name = name[i+2:]
	}
	return name
}

// macroPath is a macro invocation's full name (log::warn).
func macroPath(f *rules.File, n *sitter.Node) string {
	return strings.Join(strings.Fields(f.Text(n.ChildByFieldName("macro"))), "")
}

// statement is the expression an expression statement holds (or n).
func statement(n *sitter.Node) *sitter.Node {
	if n != nil && n.Kind() == "expression_statement" {
		if e := rules.Named(n); len(e) == 1 {
			return e[0]
		}
	}
	return n
}

// args splits a macro's token tree into its comma-separated arguments, each
// a list of tokens.
func args(n *sitter.Node) [][]*sitter.Node {
	var tt *sitter.Node
	for i := uint(0); i < n.NamedChildCount(); i++ {
		if c := n.NamedChild(i); c.Kind() == "token_tree" {
			tt = c
		}
	}
	if tt == nil {
		return nil
	}
	var out [][]*sitter.Node
	var cur []*sitter.Node
	for i := uint(1); i+1 < tt.ChildCount(); i++ { // inside the delimiters
		c := tt.Child(i)
		if c.Kind() == "," {
			out = append(out, cur)
			cur = nil
			continue
		}
		cur = append(cur, c)
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

// tokenText is the source text a macro argument's tokens span, whitespace
// collapsed.
func tokenText(f *rules.File, toks []*sitter.Node) string {
	if len(toks) == 0 {
		return ""
	}
	return strings.Join(strings.Fields(string(f.Source()[toks[0].StartByte():toks[len(toks)-1].EndByte()])), " ")
}

var codeComments = rules.CodeComments{Parse: lrust.New().ParseSyntax, Wraps: [][2]string{{"", ""}, {"fn _() {\n", "\n}"}, {"impl _ {\n", "\n}"}}, Symbol: symbol}

func commentedOut(c *rules.Context) { rules.CommentedOutCode(c, codeComments) }
