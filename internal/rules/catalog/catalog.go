// Package catalog defines the language-neutral defect rules. Language
// implementations live in internal/rules/{golang,typescript,generic}.
package catalog

import "github.com/cameron/code-evaluator/internal/rules"

// Rule IDs.
const (
	UnusedImport          = "dead-code/unused-import"
	UnusedVariable        = "dead-code/unused-variable"
	UnreachableCode       = "dead-code/unreachable-code"
	UnusedPrivateFunction = "dead-code/unused-private-function"
	UnusedExport          = "dead-code/unused-export"

	EmptyHandler   = "lost-errors/empty-handler"
	ErrorToSuccess = "lost-errors/error-to-success"
	LogAndRethrow  = "lost-errors/log-and-rethrow"

	UnresolvedImport     = "dependencies/unresolved-import"
	UndeclaredDependency = "dependencies/undeclared-dependency"
	UnusedDependency     = "dependencies/unused-dependency"

	ImportPolicy = "architecture/import-policy"

	TautologicalAssertion = "test-oracle/tautological-assertion"
	LostAsyncAssertion    = "test-oracle/lost-async-assertion"

	SuppressionDirective  = "guardrails/suppression-directive"
	ChangeNarration       = "comments/change-narration"
	RestatesCode          = "comments/restates-code"
	StubBody              = "incomplete/stub-body"
	LogAndContinue        = "lost-errors/log-and-continue"
	NeedlessCheck         = "defensive/needless-check"
	RelaxedAnalysisConfig = "guardrails/relaxed-analysis-config"

	UndeclaredKey = "config/undeclared-key"

	MixedCondition = "readability/mixed-condition"
	NestedTernary  = "readability/nested-ternary"

	UselessCatch      = "defensive/useless-catch"
	CommentedOutCode  = "comments/commented-out-code"
	EmptyClass        = "incomplete/empty-class"
	RedundantBoolean  = "readability/redundant-boolean"
	IdenticalBranches = "readability/identical-branches"
	ImmediateReturn   = "readability/immediate-return"
)

// Rules is the initial rule set.
var Rules = []rules.Rule{
	{ID: UnusedImport, Category: rules.CatDeadCode, Severity: rules.Gate,
		Summary: "An imported module or binding is never referenced in the file.",
		Limits:  []string{"name-based: a local declaration that shadows the import name counts as a use"}},
	{ID: UnusedVariable, Category: rules.CatDeadCode, Severity: rules.Gate,
		Summary: "A local variable is declared and never referenced in its enclosing function (or, for module-level TypeScript bindings, in its module).",
		Limits:  []string{"name-based within the enclosing function: a shadowing declaration with the same name that is used hides the defect", "destructuring patterns and loop variables are not checked", "names starting with _ are ignored"}},
	{ID: UnreachableCode, Category: rules.CatDeadCode, Severity: rules.Gate,
		Summary: "A statement follows return, throw, panic, break, continue or goto in the same block.",
		Limits:  []string{"only the block-local case: no constant-condition or whole-function reachability analysis", "process-exit calls (os.Exit, process.exit, log.Fatal) are not treated as terminators"}},
	{ID: UnusedPrivateFunction, Category: rules.CatDeadCode, Severity: rules.Gate,
		Summary: "A non-exported function (or private method) is never referenced where it is visible.",
		Limits:  []string{"name-based: any identifier with the same name in the visible scope counts as a use", "reflection, code generation and linker directives are not modelled"}},
	{ID: UnusedExport, Category: rules.CatDeadCode, Severity: rules.Advisory,
		Summary: "An exported function is not referenced from anywhere else in the repository.",
		Limits:  []string{"advisory: consumers outside the repository, frameworks and entry points are invisible", "name-based"}},

	{ID: EmptyHandler, Category: rules.CatLostErrors, Severity: rules.Gate,
		Summary: "A failure is caught and discarded with an empty handler (empty catch, empty .catch callback, empty err != nil branch, discarded recover()).",
		Limits:  []string{"a handler holding only a comment is reported as advisory (intent is documented but the failure is still dropped)", "no type information: dropped error results and floating promises are not detected"}},
	{ID: ErrorToSuccess, Category: rules.CatLostErrors, Severity: rules.Advisory,
		Summary: "A failure is converted into a success value without using the error (return nil / a default value from an error branch or catch).",
		Limits:  []string{"advisory: some fallbacks are intended; review whether the caller can tell the operation failed"}},

	{ID: LogAndContinue, Category: rules.CatLostErrors, Severity: rules.Advisory,
		Summary: "An error handler that only logs: the error is logged and execution continues as if the operation succeeded, or the handler logs and then returns a constant (Go: a nil error).",
		Limits: []string{"logging is recognised by name: the standard log/slog/fmt print functions, console, and methods of a value named log or logger; a project's own logging helper is not",
			"a handler that is the last statement of its function (logging at the top of a call chain) is not reported; neither is one that assigns, calls anything but a logger, rethrows, returns the error or stops",
			"TypeScript .catch/.then callbacks are reported only when the promise's value is used or awaited before more statements"}},
	{ID: LogAndRethrow, Category: rules.CatLostErrors, Severity: rules.Advisory,
		Summary: "An error handler that logs the error and then rethrows or returns it unchanged (SonarSource's S2139): whoever handles it upstream will likely log it again, so one failure shows up as several.",
		Limits: []string{"logging is recognised by name, as for log-and-continue; a handler that wraps or converts the error before passing it on is not reported",
			"advisory: a boundary that logs for its own layer on purpose is reported too"}},
	{ID: UnresolvedImport, Category: rules.CatDependencies, Severity: rules.Gate,
		Summary: "An import of repository code resolves to no file or package in the snapshot.",
		Limits:  []string{"files generated at build time and not committed are reported as unresolved", "TypeScript: package exports maps and node_modules are not read"}},
	{ID: UndeclaredDependency, Category: rules.CatDependencies, Severity: rules.Gate,
		Summary: "An external package is imported but not declared in the governing manifest (go.mod, package.json).",
		Limits:  []string{"TypeScript: declarations in any package.json between the file and the repository root count (hoisted workspaces)", "Go: replace directives and go.work files are not modelled beyond modules present in the snapshot"}},
	{ID: UnusedDependency, Category: rules.CatDependencies, Severity: rules.Advisory,
		Summary: "A declared direct dependency is not imported by any code it governs.",
		Limits:  []string{"advisory: tools, plugins, CLIs and runtime-loaded packages are used without an import", "TypeScript: only \"dependencies\" are checked, not devDependencies"}},

	{ID: ImportPolicy, Category: rules.CatArchitecture, Severity: rules.Gate,
		Summary: "An internal dependency breaks a configured architecture rule (forbidden target, or a target outside the rule's allow-list).",
		Limits:  []string{"only explicit rules from the configuration are enforced; nothing is inferred", "unit granularity is the language's graph unit (directory); test files are not in the graph"}},

	{ID: TautologicalAssertion, Category: rules.CatTestOracle, Severity: rules.Gate,
		Summary: "A test assertion compares an expression with itself, or one literal with another, so it cannot fail.",
		Limits:  []string{"expressions containing calls are not compared (they may be deliberate determinism checks)", "only recognised assertion forms (testify, expect, node:assert)"}},
	{ID: LostAsyncAssertion, Category: rules.CatTestOracle, Severity: rules.Gate,
		Summary: "An asynchronous assertion can be lost: a promise assertion that is neither awaited nor returned, or a fatal test assertion called from a goroutine.",
		Limits:  []string{"syntactic: assertions passed through helper functions are not followed"}},

	{ID: SuppressionDirective, Category: rules.CatGuardrails, Severity: rules.Advisory,
		Summary: "A comment or pragma switches a linter, the type checker or compiler warnings off: its kind, scope (whole file, block, one line), the rules it names (or all) and its reason.",
		Limits:  []string{"advisory: a bypass, not a defect; in change mode the comparison shows what a change newly switched off", "reports where analysis is off, not whether the silenced finding was real; no linter is run", "codeeval-ignore comments are listed in the suppressed findings instead"}},
	{ID: RelaxedAnalysisConfig, Category: rules.CatGuardrails, Severity: rules.Advisory,
		Summary: "Committed analysis configuration turns a check off: a strict-family TypeScript compiler option set to false, an ESLint rule set to off, a golangci-lint linter disabled.",
		Limits:  []string{"advisory: a bypass, not a defect; in change mode the comparison shows what a change newly relaxed", "only explicit settings in the files themselves: inherited (extends) settings, presets and command-line flags are not resolved", "JavaScript and YAML ESLint configs (eslint.config.js, .eslintrc.yml) are not read"}},

	{ID: ChangeNarration, Category: rules.CatComments, Severity: rules.Advisory, DefaultOff: true,
		Summary: "A comment narrates the change that wrote it (\"now uses\", \"changed to\", \"as requested\", \"refactored\") or defers the work (\"for now\", \"placeholder\", \"in a real implementation\") instead of describing the code.",
		Limits: []string{"a fixed English lexicon, each phrase anchored against ordinary uses (\"returns the new value\", \"used to compute\", \"a temporary file\" do not match); narration in other words is missed",
			"advisory: a reader decides whether the comment should describe the code or go"}},
	{ID: RestatesCode, Category: rules.CatComments, Severity: rules.Advisory,
		Summary: "A one-line comment directly above a one-line statement says nothing the statement does not: each of its content words (at least two) is a word of the statement's identifiers, keywords or operators.",
		Limits: []string{"word matching after crude stemming, with a small stop list; a comment that adds a reason in other words is not reported",
			"comments in function bodies only: doc comments on declarations are exempt; longer comments and multi-line statements are not checked"}},

	{ID: CommentedOutCode, Category: rules.CatComments, Severity: rules.Advisory,
		Summary: "A comment that holds code: its text parses with the file's own grammar (at the top level, in a function body or in a class body) and is not prose.",
		Limits: []string{"prose that parses is filtered out: text without any of ; { } ( ) = [ ] := => ->, a label (\"Note: ...\", \"TODO: fix()\", a URL), a word followed by \" (\"; code that a filter catches, or that does not parse on its own, is missed",
			"adjacent line comments are one group, tried whole and then paragraph by paragraph; a doc comment (///, //!, /** */, or a Go comment directly above a declaration whose whole text is not code) is not checked, so its examples are not reported",
			"advisory: an example kept on purpose is reported too"}},

	{ID: StubBody, Category: rules.CatIncomplete, Severity: rules.Advisory,
		Summary: "A production callable whose whole body is a not-implemented marker (a panic, thrown error or returned error whose message says it is unimplemented, not yet implemented or TODO; C# NotImplementedException) or only a TODO/FIXME comment.",
		Limits: []string{"test files are skipped; a stub kept on purpose (an unsupported operation of an interface) is reported too, and is advisory",
			"only whole bodies: a stubbed branch inside a real body is not reported"}},

	{ID: EmptyClass, Category: rules.CatIncomplete, Severity: rules.Advisory,
		Summary: "A production class with no members that says nothing else either (SonarSource's S2094): no base type, constructor parameters, type parameters, decorator, attribute or annotation, and not abstract, sealed, partial or ambient.",
		Limits: []string{"a marker class kept on purpose without a base type or annotation is reported too, and is advisory",
			"Go and Rust are not read: an empty struct is idiomatic there (a set's value, a method receiver, a unit marker type)"}},

	{ID: NeedlessCheck, Category: rules.CatDefensive, Severity: rules.Advisory,
		Summary: "A nil/null check that an earlier statement of the same block already settles: the name was just bound to a value that cannot be nil (&T{}, make, new, a literal, new T()); an earlier early-exit guard already excluded nil; or an earlier statement already dereferenced it unconditionally.",
		Limits: []string{"syntactic and name-based, within one block's direct statements: a loop, switch or try between the two sites, a closure that references the name, its address being taken, or any reassignment cancels what was known",
			"Go: a method call is not a dereference (methods may accept a nil receiver); only field reads and *x are",
			"TypeScript: after a member read only null/undefined checks are reported, never !x (an empty string or 0 is falsy); a bound value must be const"}},

	{ID: UselessCatch, Category: rules.CatDefensive, Severity: rules.Advisory,
		Summary: "A catch that only rethrows the error it caught (`catch (e) { throw e }`, C# `catch { throw; }`): without it the error propagates the same way.",
		Limits: []string{"a catch followed by another catch of the same try is not reported: rethrowing there keeps the later one from handling the error; neither is a C# catch with a `when` filter",
			"Go and Rust have no exceptions: returning an error unchanged is how it propagates"}},

	{ID: UndeclaredKey, Category: rules.CatConfig, Severity: rules.Advisory,
		Summary: "Production code reads an environment variable by its literal name, and the declaration files the CodeEval config names (configKeys.declarations, dotenv format) do not declare it.",
		Limits: []string{"unavailable, not passed, when no declaration file is configured or one is not in the snapshot; in a change where it is unavailable on one side only, its findings are not compared",
			"it does not prove the key is supplied in any deployment, nor that a declared key is",
			"only literal names: a key built at run time, read through a wrapper or a config library is not seen",
			"a commented-out assignment (# KEY=...) declares the key; a mention in docs or code comments does not"}},

	{ID: MixedCondition, Category: rules.CatReadability, Severity: rules.Advisory,
		Summary: "A condition whose && and || alternate: groups of one operator nested in a run of the other, deeper or more of them than defects.mixedCondition allows (default: 3 levels, or 3 nested groups). A flat run of one operator is never reported, however long.",
		Limits: []string{"syntax only: what the operands mean, and whether a name would help, is a reader's call, so it is advisory",
			"a negated group counts as its De Morgan dual (a && !(b || c) is flat); a range check (lo <= x && x <= hi) is one operand; ternaries, ?? and bitwise operators are operands, not groups",
			"each whole condition is measured on its own: a condition inside an operand (a lambda's, a call argument's) is another condition"}},

	{ID: NestedTernary, Category: rules.CatReadability, Severity: rules.Advisory,
		Summary: "A ternary nested in another's condition or true branch, directly or in parentheses (a ? b ? c : d : e), or a chain of ternaries nested only in false branches longer than defects.nestedTernary.maxChain (default 2: a ? x : b ? y : z passes, one more ternary is reported).",
		Limits: []string{"direct nesting only, as ESLint's no-nested-ternary: a ternary inside a call, a lambda or a JSX element within a branch is its own expression",
			"one finding per outermost ternary; a chain whose cases all compare one value is named a lookup (C#: an `x is A.B ? …` case parses as a member of the pattern in the grammar, so such a chain gets the general advice)"}},
	{ID: RedundantBoolean, Category: rules.CatReadability, Severity: rules.Advisory,
		Summary: "A boolean spelled out where the condition is the value: `if c { return true } else { return false }`, an if that returns true followed by `return false`, an if expression or ternary giving true or false, and (Rust) a comparison with a boolean literal (`x == true`).",
		Limits: []string{"only literal true and false in both places; an else-if chain (`a || b`) is not rewritten, and neither is the last of a chain of ifs that each return a literal (guards read alike)",
			"no types: a TypeScript condition that is not a boolean needs `Boolean(c)`, which the message says; comparisons with a literal are reported only in Rust (not on an index, which may be a serde_json Value): in TypeScript, C# and Kotlin `x == true` is how a nullable boolean is tested, and in Go how an interface value is"}},
	{ID: IdenticalBranches, Category: rules.CatReadability, Severity: rules.Advisory,
		Summary: "Branches of one if/else chain, switch (when, match) or ternary that do the same thing, token for token: a branch of two or more statements that repeats an earlier one, or a chain whose branches, the last an else or default, are all the same (any size).",
		Limits: []string{"as in SonarSource's S1871, a one-statement branch is reported only when every branch agrees: merging two one-line cases trades a line for a longer condition",
			"cases that cannot be merged are not compared: a Go type switch, a case that falls through, a C# pattern that declares a name or has a `when` guard, a Kotlin `is` entry (smart cast), a Rust arm with a guard or a binding",
			"same code is not the same meaning when names resolve differently in each branch (shadowing); nothing is type-checked"}},
	{ID: ImmediateReturn, Category: rules.CatReadability, Severity: rules.Advisory,
		Summary: "A local declared with a value and, in the very next statement, returned or thrown as it is (Rust: the block's last expression): `const result = compute(); return result`.",
		Limits: []string{"a declaration with a type is not read (the type may convert or check the value), nor a `using` declaration (it disposes the value)",
			"advisory: a name that says what the expression does not is a reason to keep it"}},
}

// Define adds the catalog to a registry.
func Define(r *rules.Registry) error {
	for _, rule := range Rules {
		if err := r.Define(rule); err != nil {
			return err
		}
	}
	return nil
}
