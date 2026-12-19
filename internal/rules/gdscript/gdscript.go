// Package gdscript implements the defect rules for GDScript on Tree-sitter
// syntax trees. Nothing is run or type-checked, and scenes (.tscn) are read
// only as text.
//
// Not implemented for GDScript (recorded in internal/rules/all): the rules
// about catch blocks and rethrown errors (GDScript has no exceptions), the
// dependency-manifest rules (Godot has no package manager: add-ons are
// copied into the project), unused public functions (every member is public
// and reachable by name) and needless null checks (objects can be freed at
// any time, so a null or is_instance_valid check is rarely provably
// needless).
package gdscript

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	lgd "github.com/cameron/code-evaluator/internal/lang/gdscript"
	"github.com/cameron/code-evaluator/internal/rules"
	"github.com/cameron/code-evaluator/internal/rules/catalog"
)

// Language is the adapter ID these implementations target.
const Language = "gdscript"

// Register adds the GDScript implementations.
func Register(r *rules.Registry) error {
	impls := []rules.Impl{
		{Rule: catalog.UnusedImport, Check: unusedImport,
			Note: "a script or class constant or variable whose value is preload() or load() of a literal path (GDScript's import) and whose name no GDScript file of the repository references"},
		{Rule: catalog.UnusedVariable, FileLocal: true, Check: unusedVariable,
			Note: "local var declarations in functions, constructors, lambdas and accessors (not _-prefixed) whose name the enclosing callable never references"},
		{Rule: catalog.UnreachableCode, FileLocal: true, Check: unreachable,
			Note: "statements after return, break or continue in the same block"},
		{Rule: catalog.UnusedPrivateFunction, Check: unusedPrivate,
			Note: "functions named with a leading _ (private by convention; not engine callbacks such as _ready or _process, not annotated, not in tests) whose name appears nowhere else as a word in the repository's GDScript, scenes (.tscn), resources (.tres) or project.godot, so string calls (call(\"_x\")) and editor signal connections count as uses"},
		{Rule: catalog.EmptyHandler, FileLocal: true, Check: emptyHandler,
			Note: "GDScript has no exceptions; an error is a returned Error code: `if err != OK:` (or Error.OK) whose body is only pass, without an elif or else (a comment in it is taken as the decision)"},
		{Rule: catalog.UnresolvedImport, Check: unresolvedImport,
			Note: "res:// and relative paths in extends, preload() and load() (also ResourceLoader.load()) string literals naming a file that is not in the repository; res:// is the directory of the nearest project.godot (the repository root without one); uid:// and user:// paths are not read"},
		{Rule: catalog.TautologicalAssertion, FileLocal: true, Check: tautological,
			Note: "in test files: GUT assert_eq/assert_ne/assert_same/assert_eq_deep/assert_almost_eq of call-free identical expressions or two literals, assert_true(true), assert_false(false), assert_null(null) and assert(true); gdUnit4 assert_*(a).is_equal(b)/is_same(b) likewise"},
		{Rule: catalog.LostAsyncAssertion, FileLocal: true, Check: lostAsync,
			Note: "in test files: a lambda that asserts (assert*, fail_test) passed to Thread.start(), WorkerThreadPool.add_task() or add_group_task() in a test function that never calls wait_to_finish() or wait_for_(group_)task_completion(): the test can end before the assertion runs; signals and await are not read"},
		{Rule: catalog.SuppressionDirective, FileLocal: true, Check: suppressionDirective,
			Note: "@warning_ignore(...) (its declaration or statement), @warning_ignore_start(...) to @warning_ignore_restore(...) or the end of the file, and gdtoolkit's # gdlint: ignore= (one line) and # gdlint: disable= to enable= comments, with their names and a trailing comment as the reason"},
		{Rule: catalog.RelaxedAnalysisConfig, Check: relaxedConfig,
			Note: "project.godot gdscript/warnings/enable=false, and a gdscript/warnings/<name> level below its Godot 4 default (0 ignore, 1 warn, 2 error; most warnings default to warn); gdlintrc/.gdlintrc disable lists"},
		{Rule: catalog.UndeclaredKey, Check: undeclaredKey,
			Note: "OS.get_environment(\"K\") and OS.has_environment(\"K\") with a literal key, in non-test files"},
		{Rule: catalog.StubBody, FileLocal: true, Check: stubBody,
			Note: "functions and constructors whose body (pass aside) is only push_error/printerr/assert with a not-implemented or TODO message, or only a TODO/FIXME comment; a body of only pass is not a stub (an engine callback or a deliberate no-op); test files skipped"},
		{Rule: catalog.EmptyClass, FileLocal: true, Check: emptyClass,
			Note: "inner classes (class X:) without extends whose body is only pass; a script (a file) without members is not read: extends or class_name give it a meaning"},
		{Rule: catalog.CommentedOutCode, FileLocal: true, Check: commentedOut,
			Note: "# comments (## doc comments excluded), tried as a script"},
		{Rule: catalog.RedundantBoolean, FileLocal: true, Check: func(c *rules.Context) { rules.RedundantBooleans(c, syntax) },
			Note: "if/else returning or giving true and false (elif chains are not merged), and an if returning one followed by `return` of the other; comparisons with true or false are not read (a Variant may hold any value)"},
		{Rule: catalog.IdenticalBranches, FileLocal: true, Check: func(c *rules.Context) { rules.IdenticalBranches(c, syntax) },
			Note: "if/elif/else chains and match sections (a section that binds a name with var, or has a when guard, is not merged)"},
		{Rule: catalog.ImmediateReturn, FileLocal: true, Check: func(c *rules.Context) { rules.ImmediateReturns(c, syntax) },
			Note: "`var x = v` (no type, no :=) followed by `return x`"},
		{Rule: catalog.MixedCondition, FileLocal: true, Check: func(c *rules.Context) { rules.MixedConditions(c, symbol, nil) },
			Note: "and/&& and or/|| in binary operators, parentheses and `not`/`!`"},
		{Rule: catalog.NestedTernary, FileLocal: true, Check: nestedTernary,
			Note: "a ternary (x if c else y) in another's condition or true branch, or a chain of more than defects.nestedTernary.maxChain in false branches; a ternary in a call's arguments or a lambda is its own expression"},
		{Rule: catalog.ChangeNarration, FileLocal: true, Check: func(c *rules.Context) { rules.NarratingComments(c, symbol) },
			Note: "every # comment, ## doc comments included"},
		{Rule: catalog.RestatesCode, FileLocal: true, Check: func(c *rules.Context) { rules.RestatingComments(c, blocks, symbol) },
			Note: "comments in function bodies above a one-line statement"},
	}
	for _, impl := range impls {
		impl.Language = Language
		if err := r.Implement(impl); err != nil {
			return err
		}
	}
	return nil
}

// blocks hold statements.
var blocks = map[string]bool{"body": true}

// members are the declarations a symbol is named after.
var members = map[string]bool{"function_definition": true, "constructor_definition": true, "variable_statement": true}

// symbol names the declaration enclosing n as the adapter does: its
// classes (the script's class_name first) and member, Player.Inner.foo.
func symbol(f *rules.File, n *sitter.Node) string {
	var parts []string
	for p := n; p != nil; p = p.Parent() {
		switch {
		case members[p.Kind()] && len(parts) == 0 && topLevel(p):
			parts = append(parts, member(f, p))
		case p.Kind() == "class_definition":
			parts = append(parts, f.Text(p.ChildByFieldName("name")))
		}
	}
	if cn := lgd.ClassName(f.Root(), f.Source()); cn != "" {
		parts = append(parts, cn)
	}
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return strings.Join(parts, ".")
}

// topLevel reports a declaration of a script or class body, not a local.
func topLevel(n *sitter.Node) bool {
	p := n.Parent()
	return p != nil && (p.Kind() == "source" || p.Kind() == "class_body")
}

// member is a member declaration's name (_init for a constructor).
func member(f *rules.File, n *sitter.Node) string {
	if n.Kind() == "constructor_definition" {
		return "_init"
	}
	return f.Text(n.ChildByFieldName("name"))
}
