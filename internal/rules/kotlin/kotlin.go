// Package kotlin implements the defect rules for Kotlin on Tree-sitter
// syntax trees. Nothing is compiled or type-checked.
//
// Not implemented for Kotlin (recorded in internal/rules/all): the
// undeclared and unused dependency rules, which need a mapping from Gradle
// coordinates (including version catalogs) to the packages each artifact
// provides.
package kotlin

import (
	"regexp"
	"slices"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	lkt "github.com/cameron/code-evaluator/internal/lang/kotlin"
	"github.com/cameron/code-evaluator/internal/rules"
	"github.com/cameron/code-evaluator/internal/rules/catalog"
)

// Language is the adapter ID these implementations target.
const Language = "kotlin"

// Register adds the Kotlin implementations.
func Register(r *rules.Registry) error {
	impls := []rules.Impl{
		{Rule: catalog.UnusedImport, FileLocal: true, Check: unusedImport,
			Note: "single-name imports (or their alias) whose name appears nowhere else in the file, KDoc [links] included; wildcard imports and imports of operator-convention names (getValue, plus, invoke, componentN ...) are skipped"},
		{Rule: catalog.UnusedVariable, FileLocal: true, Check: unusedVariable,
			Note: "local val/var declarations with a plain name never referenced in their function ($name templates count); destructuring declarations, loop variables and names starting with _ are skipped"},
		{Rule: catalog.UnreachableCode, FileLocal: true, Check: unreachable,
			Note: "statements after return, throw, break or continue (labelled or not) in the same block or lambda; local declarations are ignored; calls returning Nothing (TODO(), error()) are not terminators"},
		{Rule: catalog.UnusedPrivateFunction, Check: unusedPrivate,
			Note: "private functions without annotations, override or operator, whose name appears nowhere else in the repository's Kotlin (name-based)"},
		{Rule: catalog.UnusedExport, Check: unusedExport,
			Note: "internal top-level functions (visible only to their module, the counterpart of Go's internal/), without annotations, never referenced by name anywhere else in the repository's Kotlin; public functions are not checked"},
		{Rule: catalog.EmptyHandler, FileLocal: true, Check: emptyHandler,
			Note: "empty catch blocks (advisory when they hold only a comment or name the exception _), and runCatching { } whose result is dropped as a statement"},
		{Rule: catalog.ErrorToSuccess, FileLocal: true, Check: errorToSuccess,
			Note: "catch blocks whose only statement returns a constant (null, a literal, emptyList() ...) or nothing, or is a constant used as the try's value; runCatching { }.getOrNull(), .getOrDefault(...) and .getOrElse { } that does not read the exception"},
		{Rule: catalog.LogAndContinue, FileLocal: true, Check: logAndContinue,
			Note: "catch blocks that only call println/print, System.out/err, printStackTrace, Log/Timber or a log/logger member, followed by more statements, or that do so and then return or yield a constant (not false), unless the try has a finally block; runCatching { }.onFailure { log } dropped as a statement before more statements"},
		{Rule: catalog.UnresolvedImport, Check: unresolvedImport,
			Note: "an import whose package (the segments before the first capitalised one, or all but the last) is declared by the repository's Kotlin but whose name no Kotlin file of that package declares at top level and no .java file at that path provides; a package with a Kotlin file the rules could not read (syntax errors) is not judged; Android-generated R, BuildConfig, Manifest and view-binding classes are skipped"},
		{Rule: catalog.TautologicalAssertion, FileLocal: true, Check: tautological,
			Note: "assertEquals/assertSame/assertNotEquals/assertContentEquals (JUnit, kotlin.test; a JUnit 4 message first is skipped), assertThat(a).isEqualTo(b)/isSameAs, expectThat (Strikt), Hamcrest assertThat(a, equalTo(b)/is(b)) and Kotest shouldBe/shouldNotBe comparing call-free identical expressions or two literals; assertTrue(true), assertFalse(false), assertNull(null)"},
		{Rule: catalog.LostAsyncAssertion, FileLocal: true, Check: lostAsync,
			Note: "assertions (assert*, fail, verify, expect*, Kotest should*) inside a lambda run on another thread: thread { }, Thread { }, GlobalScope.launch/async { }, executor.execute { }; coroutines launched in runBlocking/runTest propagate failures and are not reported"},
		{Rule: catalog.SuppressionDirective, FileLocal: true, Check: suppressionDirective,
			Note: "@Suppress, @file:Suppress and @SuppressWarnings with their names (ktlint:, detekt: or compiler and IDE inspection names) and a trailing comment as the reason; //noinspection comments; // ktlint-disable comments (the line they trail, else to a ktlint-enable or the end of the file)"},
		{Rule: catalog.RelaxedAnalysisConfig, Check: relaxedConfig,
			Note: "detekt YAML (detekt*.yml/.yaml): rules and rule sets with active: false and build.maxIssues above 0; .editorconfig ktlint_* = disabled and disabled_rules; Android lint.xml issues with severity ignore; build.gradle(.kts): suppressWarnings = true, allWarningsAsErrors = false, ignoreFailures = true, abortOnError = false and lint disable lists"},
		{Rule: catalog.RedundantBoolean, FileLocal: true, Check: func(c *rules.Context) { rules.RedundantBooleans(c, syntax) },
			Note: "if/else returning true and false, `if (c) true else false` expressions, and an if returning one followed by `return` of the other"},
		{Rule: catalog.IdenticalBranches, FileLocal: true, Check: func(c *rules.Context) { rules.IdenticalBranches(c, syntax) },
			Note: "if/else chains and when entries (`is` entries smart-cast and are not merged)"},
		{Rule: catalog.ImmediateReturn, FileLocal: true, Check: func(c *rules.Context) { rules.ImmediateReturns(c, syntax) },
			Note: "`val x = v` (var; one name, no type, delegate or accessor) followed by `return x` or `throw x`"},
		{Rule: catalog.LogAndRethrow, FileLocal: true, Check: logAndRethrow,
			Note: "catch blocks that only log (println, System.out/err, a log/logger value, Timber) and then `throw e` for the caught `e`"},
		{Rule: catalog.EmptyClass, FileLocal: true, Check: emptyClass,
			Note: "classes with no body or an empty one, no constructor parameters, supertypes, type parameters or annotations; interfaces, objects and sealed, abstract, enum, annotation, data, value and expect classes are not read"},
		{Rule: catalog.CommentedOutCode, FileLocal: true, Check: commentedOut,
			Note: "// and /* */ comments (KDoc /** */ excluded); tried as a file, a function body and a class body"},
		{Rule: catalog.ChangeNarration, FileLocal: true, Check: func(c *rules.Context) { rules.NarratingComments(c, symbol) },
			Note: "every comment and KDoc except lint, type-checker and codeeval directives"},
		{Rule: catalog.RestatesCode, FileLocal: true, Check: func(c *rules.Context) { rules.RestatingComments(c, ktBlocks, symbol) },
			Note: "comments in function bodies and lambdas above a one-line statement"},
		{Rule: catalog.MixedCondition, FileLocal: true, Check: func(c *rules.Context) { rules.MixedConditions(c, symbol, nil) },
			Note: "&& and || in binary expressions, parentheses and `!`"},
		{Rule: catalog.StubBody, FileLocal: true, Check: stubBody,
			Note: "functions whose block or expression body is only TODO(), throw NotImplementedError(...), another throw or error(...) whose message marks it unimplemented, or a TODO/FIXME comment"},
		{Rule: catalog.NeedlessCheck, Check: needlessCheck,
			Note: "a null check (== null, != null, ?., ?:, !!) of a parameter or local whose declared type is not nullable (type parameters excepted), or of a parameter or local val after an `if (x == null)` guard that returns, throws, breaks or continues, or after requireNotNull(x)/checkNotNull(x), earlier in the same block; a same-named declaration elsewhere in the function cancels it, and a type alias declared in the repository's Kotlin (it may stand for a nullable type) is not judged; a library's alias is not seen. The compiler warns about the first kind; it is reported because a build may not fail on warnings"},
		{Rule: catalog.UselessCatch, FileLocal: true, Check: uselessCatch,
			Note: "the last catch block of a try whose only statement is `throw e` for the caught `e`"},
		{Rule: catalog.UndeclaredKey, Check: undeclaredKey,
			Note: "System.getenv(\"K\") (also java.lang.System, or getenv imported) with a literal key, in non-test files; System.getProperty reads JVM properties, not the environment, and is not read"},
	}
	for _, impl := range impls {
		impl.Language = Language
		if err := r.Implement(impl); err != nil {
			return err
		}
	}
	r.Prepare(Language, func(f *rules.File) {
		fileNames(f)
		fileFunctions(f, "private")
		fileFunctions(f, "internal")
		fileKeyReads(f)
		fileTopNames(f)
		fileAliases(f)
	})
	return nil
}

// ktBlocks hold statements.
var ktBlocks = map[string]bool{"block": true, "lambda_literal": true}

// memberParents are where a member or top-level declaration sits.
var memberParents = map[string]bool{"source_file": true, "class_body": true, "enum_class_body": true}

// typeKinds declare a type.
var typeKinds = map[string]bool{"class_declaration": true, "object_declaration": true, "companion_object": true}

// member is the name of a member or top-level callable declaration, or "".
func member(f *rules.File, p *sitter.Node) string {
	if p.Parent() == nil || !memberParents[p.Parent().Kind()] {
		return ""
	}
	switch p.Kind() {
	case "function_declaration":
		return f.Text(p.ChildByFieldName("name"))
	case "property_declaration":
		return lkt.PropertyName(p, f.Source())
	case "secondary_constructor":
		return "constructor"
	case "anonymous_initializer":
		return "init"
	}
	return ""
}

// symbol names the enclosing declaration of n as Type.member (the innermost
// type; local functions belong to the function they are in).
func symbol(f *rules.File, n *sitter.Node) string {
	mem, typ := "", ""
	for p := n; p != nil; p = p.Parent() {
		if mem == "" {
			mem = member(f, p)
		}
		if typeKinds[p.Kind()] {
			typ = lkt.TypeName(p, f.Source())
			break
		}
	}
	switch {
	case typ != "" && mem != "":
		return typ + "." + mem
	case mem != "":
		return mem
	}
	return typ
}

// statements are a block's or lambda's statements.
func statements(n *sitter.Node) []*sitter.Node {
	var out []*sitter.Node
	for _, s := range rules.Named(n) {
		if s.Kind() != "lambda_parameters" && s.Kind() != "label" {
			out = append(out, s)
		}
	}
	return out
}

// name is an identifier's text unless it is a keyword the grammar reads as
// an identifier.
func name(f *rules.File, n *sitter.Node) string {
	if n == nil || n.Kind() != "identifier" {
		return ""
	}
	if t := f.Text(n); !lkt.Keyword(t) {
		return t
	}
	return ""
}

// callee is the name a call calls (its member name for a.b()), and the
// object for a member call.
func callee(f *rules.File, call *sitter.Node) (string, *sitter.Node) {
	if call == nil || call.Kind() != "call_expression" {
		return "", nil
	}
	fn := lkt.Callee(call)
	switch {
	case fn == nil:
	case fn.Kind() == "identifier":
		return f.Text(fn), nil
	case fn.Kind() == "navigation_expression":
		obj, nm := lkt.Navigation(fn)
		return f.Text(nm), obj
	}
	return "", nil
}

// args are a call's argument expressions (a trailing lambda last).
func args(call *sitter.Node) []*sitter.Node {
	var out []*sitter.Node
	for _, ch := range rules.Named(call) {
		switch ch.Kind() {
		case "value_arguments":
			for _, a := range rules.Named(ch) {
				if v := rules.Named(a); len(v) > 0 {
					out = append(out, v[len(v)-1])
				}
			}
		case "annotated_lambda":
			if l := firstOf(ch, "lambda_literal"); l != nil {
				out = append(out, l)
			}
		}
	}
	return out
}

// lambdaArg is a call's trailing lambda, or nil.
func lambdaArg(call *sitter.Node) *sitter.Node {
	if a := firstOf(call, "annotated_lambda"); a != nil {
		return firstOf(a, "lambda_literal")
	}
	return nil
}

func firstOf(n *sitter.Node, kinds ...string) *sitter.Node {
	for _, c := range rules.Named(n) {
		for _, k := range kinds {
			if c.Kind() == k {
				return c
			}
		}
	}
	return nil
}

// jump reports a statement that leaves its block: return, throw, break or
// continue (labelled or not).
func jump(f *rules.File, s *sitter.Node) bool {
	switch s.Kind() {
	case "return_expression", "throw_expression":
		return true
	case "identifier":
		return f.Text(s) == "break" || f.Text(s) == "continue"
	}
	return lkt.LabelledJump(s, f.Source())
}

// constant reports a constant expression: a literal without templates,
// true/false/null, or an empty collection (emptyList(), listOf() ...).
func constant(f *rules.File, n *sitter.Node) bool {
	if n == nil {
		return false
	}
	switch n.Kind() {
	case "number_literal", "float_literal", "character_literal":
		return true
	case "string_literal":
		return !rules.Contains(n, "interpolation") && len(lkt.TemplateNames(n, f.Source())) == 0
	case "identifier":
		t := f.Text(n)
		return t == "true" || t == "false" || t == "null"
	case "parenthesized_expression":
		return len(rules.Named(n)) == 1 && constant(f, rules.Named(n)[0])
	case "unary_expression": // -1, +0.5
		op, arg := n.ChildByFieldName("operator"), n.ChildByFieldName("argument")
		return op != nil && (op.Kind() == "-" || op.Kind() == "+") && arg != nil && (arg.Kind() == "number_literal" || arg.Kind() == "float_literal")
	case "call_expression":
		nm, obj := callee(f, n)
		return obj == nil && emptyCollection.MatchString(nm) && len(args(n)) == 0
	}
	return false
}

var emptyCollection = regexp.MustCompile(`^(?:empty(?:List|Map|Set|Array|Sequence)|(?:mutable)?(?:listOf|mapOf|setOf)|arrayOf)$`)

// discarded reports a statement whose value nobody uses: in a block or
// lambda with more statements after it, or last in a block that is a
// function, loop, init or accessor body.
func discarded(n *sitter.Node) bool {
	par := n.Parent()
	if par == nil || !ktBlocks[par.Kind()] {
		return false
	}
	if rules.Followed(n) {
		return true
	}
	if par.Kind() != "block" || par.Parent() == nil {
		return false
	}
	switch par.Parent().Kind() {
	case "function_body", "for_statement", "while_statement", "do_while_statement", "anonymous_initializer", "secondary_constructor", "finally_block":
		return true
	}
	return false
}

// ---- dead code ----

func unreachable(c *rules.Context) {
	c.EachNode(false, []string{"block", "lambda_literal"}, func(f *rules.File, n *sitter.Node) {
		stmts := statements(n)
		for i, s := range stmts {
			if !jump(f, s) {
				continue
			}
			if next := firstStatement(stmts[i+1:]); next != nil {
				c.AtNode(f, next, symbol, "after:"+rules.Norm(f.Text(s))+"|"+rules.Norm(f.Text(next)),
					"unreachable: `"+rules.Norm(f.Text(next))+"` follows `"+rules.Norm(f.Text(s))+"`", "")
			}
			return
		}
	})
}

// firstStatement is the first of stmts that runs code (a local function,
// class or object declaration does not), or nil.
func firstStatement(stmts []*sitter.Node) *sitter.Node {
	for _, s := range stmts {
		switch s.Kind() {
		case "function_declaration", "class_declaration", "object_declaration":
		default:
			return s
		}
	}
	return nil
}

// callableKinds are the declarations with a body of their own.
var callableKinds = map[string]bool{"function_declaration": true, "anonymous_initializer": true, "secondary_constructor": true, "getter": true, "setter": true}

// identifierCounts counts identifiers and $name templates under n.
func identifierCounts(f *rules.File, n *sitter.Node, skip ...string) map[string]int {
	out := map[string]int{}
	rules.Walk(n, func(c *sitter.Node) bool {
		for _, k := range skip {
			if c.Kind() == k {
				return false
			}
		}
		switch c.Kind() {
		case "identifier":
			out[f.Text(c)]++
		case "string_literal", "multiline_string_literal":
			for _, t := range lkt.TemplateNames(c, f.Source()) {
				out[t]++
			}
		}
		return true
	})
	return out
}

// outerCallable reports a declaration with a body of its own that is not a
// local function: locals are counted across all of it.
func outerCallable(m *sitter.Node) bool {
	if m.Kind() == "function_declaration" {
		return m.Parent() == nil || memberParents[m.Parent().Kind()]
	}
	return callableKinds[m.Kind()]
}

func unusedVariable(c *rules.Context) {
	for _, f := range c.Files {
		rules.Walk(f.Root(), func(m *sitter.Node) bool {
			if !outerCallable(m) {
				return true
			}
			unusedLocals(c, f, m)
			return false
		})
	}
}

// unusedLocals reports the locals of callable m whose name occurs once in
// it (their declaration).
func unusedLocals(c *rules.Context, f *rules.File, m *sitter.Node) {
	names := identifierCounts(f, m)
	rules.Walk(m, func(n *sitter.Node) bool {
		if n != m && outerCallable(n) {
			return false // an accessor of a local object, counted on its own
		}
		if n.Kind() != "property_declaration" || n.Parent() == nil || !ktBlocks[n.Parent().Kind()] {
			return true
		}
		nm := firstOf(firstOf(n, "variable_declaration"), "identifier")
		if local := f.Text(nm); nm != nil && !strings.HasPrefix(local, "_") && names[local] <= 1 {
			c.AtNode(f, nm, symbol, "var:"+local, "local variable "+local+" is declared and never used", "")
		}
		return true
	})
}

// fileNames counts identifiers and $name templates in a file (cached by
// content).
func fileNames(f *rules.File) map[string]int { return f.Counts("kt:names", wholeFile) }

// wholeFile counts the identifiers and $name templates of a whole file.
func wholeFile(f *rules.File) map[string]int { return identifierCounts(f, f.Root()) }

// allNames counts identifiers and $name templates across the repository's
// Kotlin.
func allNames(c *rules.Context) map[string]int { return c.SumCounts("kt:allNames", fileNames) }

type function struct {
	name, sym string
	line      int
}

// functions lists the file's function declarations with a body and the
// visibility modifier (internal ones at top level only), without
// annotations, override, operator, external, expect or actual.
func functions(f *rules.File, visibility string) []function {
	topLevel := visibility == "internal"
	var out []function
	rules.Walk(f.Root(), func(n *sitter.Node) bool {
		if n.Kind() != "function_declaration" {
			return true
		}
		par := n.Parent()
		if par == nil || !memberParents[par.Kind()] || topLevel && par.Kind() != "source_file" || firstOf(n, "function_body") == nil {
			return false
		}
		mods := lkt.Modifiers(n, f.Source())
		if !mods[visibility] || mods["override"] || mods["operator"] || mods["external"] || mods["actual"] || mods["expect"] || lkt.Annotated(n) {
			return false
		}
		if nm := f.Text(n.ChildByFieldName("name")); nm != "" && nm != "main" {
			out = append(out, function{nm, symbol(f, n), rules.Line(n)})
		}
		return false
	})
	return out
}

// fileFunctions lists the private functions, or the internal top-level
// ones, that are candidates for the unused checks (cached by content).
func fileFunctions(f *rules.File, visibility string) []function {
	return f.Memo("kt:"+visibility, func() any { return functions(f, visibility) }).([]function)
}

func unusedPrivate(c *rules.Context) {
	total := allNames(c)
	for _, f := range c.Files {
		for _, m := range fileFunctions(f, "private") {
			if total[m.name] > 1 {
				continue
			}
			c.Report(rules.Finding{File: f.Path, Line: m.line, Symbol: m.sym, Key: "func:" + m.sym,
				Message: "private function " + m.sym + " is never referenced (name-based, across the repository's Kotlin)"})
		}
	}
}

func unusedExport(c *rules.Context) {
	total := allNames(c)
	for _, f := range c.Files {
		if f.Test() {
			continue
		}
		for _, m := range fileFunctions(f, "internal") {
			if total[m.name] > 1 {
				continue
			}
			c.Report(rules.Finding{File: f.Path, Line: m.line, Symbol: m.sym, Key: "func:" + m.sym,
				Message: "internal function " + m.name + " is not referenced anywhere in the repository (name-based)"})
		}
	}
}

// operatorNames are used by syntax, not by name: an import of one is kept.
var operatorNames = regexp.MustCompile(`^(?:getValue|setValue|provideDelegate|plus|minus|times|div|rem|mod|rangeTo|rangeUntil|unaryPlus|unaryMinus|not|inc|dec|contains|get|set|invoke|plusAssign|minusAssign|timesAssign|divAssign|remAssign|modAssign|iterator|next|hasNext|compareTo|equals|component\d+)$`)

// kdocLink matches a KDoc [Name] or [Name.member] link.
var kdocLink = regexp.MustCompile(`\[([A-Za-z_][A-Za-z0-9_]*)`)

func unusedImport(c *rules.Context) {
	for _, f := range c.Files {
		var used map[string]int
		for _, imp := range rules.Named(f.Root()) {
			if imp.Kind() != "import" || rules.HasChild(imp, "*") {
				continue
			}
			if used == nil {
				used = importUses(f)
			}
			path, nm := importedName(f, imp)
			if used[nm] == 0 && !operatorNames.MatchString(nm) {
				c.AtNode(f, imp, symbol, "import:"+path, "import "+rules.Norm(strings.TrimPrefix(f.Text(imp), "import "))+" is never used in the file", "")
			}
		}
	}
}

// importUses counts the names a file uses outside its imports: identifiers,
// $name templates and KDoc [links].
func importUses(f *rules.File) map[string]int {
	used := identifierCounts(f, f.Root(), "import", "package_header")
	rules.Walk(f.Root(), func(n *sitter.Node) bool {
		if rules.IsComment(n.Kind()) {
			for _, m := range kdocLink.FindAllStringSubmatch(f.Text(n), -1) {
				used[m[1]]++
			}
		}
		return true
	})
	return used
}

// importedName is an import's path and the name it brings into the file
// (its alias, or its last segment).
func importedName(f *rules.File, imp *sitter.Node) (path, name string) {
	path = f.Text(firstOf(imp, "qualified_identifier", "identifier"))
	if alias := aliasOf(f, imp); alias != "" {
		return path, alias
	}
	return path, path[strings.LastIndex(path, ".")+1:]
}

func aliasOf(f *rules.File, imp *sitter.Node) string {
	alias := false
	for i := uint(0); i < imp.ChildCount(); i++ {
		switch ch := imp.Child(i); {
		case ch.Kind() == "as":
			alias = true
		case alias && ch.Kind() == "identifier":
			return f.Text(ch)
		}
	}
	return ""
}

// ---- lost errors ----

// catchBody is a catch block's block.
func catchBody(n *sitter.Node) *sitter.Node { return firstOf(n, "block") }

// handlers deal with a Result's failure before the rest of a chain sees it.
var handlers = map[string]bool{"onFailure": true, "recover": true, "recoverCatching": true, "fold": true}

// runCatchingRoot is the runCatching call a call chain starts from
// (runCatching { }.map { }.getOrNull()), or nil; also nil when a call on
// the way handles the failure (onFailure, recover, recoverCatching, fold).
func runCatchingRoot(f *rules.File, call *sitter.Node) *sitter.Node {
	for n := call; n != nil && n.Kind() == "call_expression"; {
		nm, obj := callee(f, n)
		switch {
		case nm == "runCatching" && lambdaArg(n) != nil:
			return n
		case obj == nil || handlers[nm]:
			return nil
		}
		n = obj
	}
	return nil
}

func emptyHandler(c *rules.Context) {
	c.EachNode(false, []string{"catch_block", "call_expression"}, func(f *rules.File, n *sitter.Node) {
		if n.Kind() == "catch_block" {
			emptyCatch(c, f, n)
			return
		}
		if nm, _ := callee(f, n); nm == "runCatching" && lambdaArg(n) != nil && discarded(n) {
			c.AtNode(f, n, symbol, "runCatching-dropped", "the result of runCatching { } is dropped: every exception the block throws is discarded", "")
		}
	})
}

// emptyCatch reports a catch block without statements (advisory when it
// holds a comment).
func emptyCatch(c *rules.Context, f *rules.File, n *sitter.Node) {
	body := catchBody(n)
	if body == nil || len(rules.Named(body)) > 0 {
		return
	}
	sev, msg := rules.Gate, "empty catch block discards the exception"
	switch {
	case rules.HasComment(body):
		sev, msg = rules.Advisory, msg+" (the block holds only a comment)"
	case f.Text(firstOf(n, "identifier")) == "_":
		sev, msg = rules.Advisory, msg+" (it is named _: ignored on purpose)"
	}
	c.AtNode(f, n, symbol, "empty-catch", msg, sev)
}

// valueUsed reports whether a try expression's value is used (it is not a
// statement of a block or lambda).
func valueUsed(try *sitter.Node) bool {
	par := try.Parent()
	if par != nil && par.Kind() == "lambda_literal" {
		return !rules.Followed(try) // a lambda's last expression is its value
	}
	return par != nil && !ktBlocks[par.Kind()]
}

func errorToSuccess(c *rules.Context) {
	c.EachNode(false, []string{"catch_block", "call_expression"}, func(f *rules.File, n *sitter.Node) {
		if n.Kind() == "catch_block" {
			catchToValue(c, f, n)
		} else {
			runCatchingFallback(c, f, n)
		}
	})
}

// catchToValue reports a catch block whose only statement returns a
// constant or nothing, or is a constant used as the try's value.
func catchToValue(c *rules.Context, f *rules.File, n *sitter.Node) {
	stmts := statements(catchBody(n))
	if len(stmts) != 1 {
		return
	}
	s, v := stmts[0], stmts[0]
	if s.Kind() == "return_expression" {
		vals := returnValue(s)
		v = nil
		if len(vals) > 0 {
			v = vals[0]
		}
	} else if !valueUsed(n.Parent()) {
		return
	}
	if v == nil || constant(f, v) {
		c.AtNode(f, n, symbol, "catch:"+rules.Norm(f.Text(s)),
			"catch block only does `"+rules.Norm(f.Text(s))+"`: the failure becomes an ordinary value and the exception is not used", "")
	}
}

// fallbacks are the Result accessors that give a value for a failure.
var fallbacks = map[string]bool{"getOrNull": true, "getOrDefault": true, "getOrElse": true}

// runCatchingFallback reports runCatching { }.getOrNull(), .getOrDefault()
// and .getOrElse { } that does not read the exception.
func runCatchingFallback(c *rules.Context, f *rules.File, n *sitter.Node) {
	nm, obj := callee(f, n)
	if !fallbacks[nm] || obj == nil || runCatchingRoot(f, obj) == nil {
		return
	}
	if l := lambdaArg(n); nm == "getOrElse" && (l == nil || readsException(f, l)) {
		return
	}
	c.AtNode(f, n, symbol, "runCatching:"+nm, "runCatching { }."+nm+" turns every failure into a fallback value without using the exception", "")
}

// returnValue is a return expression's value (empty for a bare return).
func returnValue(ret *sitter.Node) []*sitter.Node {
	var out []*sitter.Node
	for i := uint(0); i < ret.ChildCount(); i++ {
		v := ret.Child(i)
		if v.IsNamed() && !rules.IsComment(v.Kind()) && ret.FieldNameForChild(uint32(i)) != "label" {
			out = append(out, v)
		}
	}
	return out
}

// readsException reports whether a lambda reads its parameter (it, or the
// one it names).
func readsException(f *rules.File, l *sitter.Node) bool {
	param := "it"
	if ps := firstOf(l, "lambda_parameters"); ps != nil {
		if v := firstOf(ps, "variable_declaration"); v != nil {
			param = f.Text(firstOf(v, "identifier"))
		}
	}
	return reads(f, l, param)
}

// reads reports whether lambda l reads name, outside nested lambdas that
// rebind it (an implicit it, or a parameter of the same name).
func reads(f *rules.File, l *sitter.Node, name string) bool {
	found := false
	rules.Walk(l, func(n *sitter.Node) bool {
		switch {
		case found, n.Kind() == "lambda_parameters":
			return false
		case n != l && n.Kind() == "lambda_literal" && rebinds(f, n, name):
			return false
		case n.Kind() == "identifier" && f.Text(n) == name:
			found = true
		case n.Kind() == "string_literal" || n.Kind() == "multiline_string_literal":
			found = slices.Contains(lkt.TemplateNames(n, f.Source()), name)
		}
		return !found
	})
	return found
}

// rebinds reports whether a lambda binds name: it as its implicit
// parameter, or a parameter of that name.
func rebinds(f *rules.File, l *sitter.Node, name string) bool {
	ps := firstOf(l, "lambda_parameters")
	if ps == nil {
		return name == "it"
	}
	bound := false
	rules.Walk(ps, func(n *sitter.Node) bool {
		bound = bound || n.Kind() == "identifier" && f.Text(n) == name
		return !bound
	})
	return bound
}

// ---- test oracle ----

var assertEqual = map[string]bool{"assertEquals": true, "assertSame": true, "assertNotEquals": true, "assertNotSame": true, "assertContentEquals": true, "assertArrayEquals": true}
var fluentEqual = map[string]bool{"isEqualTo": true, "isSameAs": true, "isSameInstanceAs": true, "isNotEqualTo": true, "isNotSameAs": true}
var kotestEqual = map[string]bool{"shouldBe": true, "shouldNotBe": true, "shouldBeSameInstanceAs": true, "shouldEqual": true}

// constantAsserts are the assertions that pass for one constant argument.
var constantAsserts = map[string]string{"assertTrue": "true", "assert": "true", "assertFalse": "false", "assertNull": "null"}

// matchers are Hamcrest's equality matchers: assertThat(a, equalTo(b)).
var matchers = map[string]bool{"equalTo": true, "is": true, "`is`": true}

// subjects start a fluent assertion: assertThat(a).isEqualTo(b).
var subjects = map[string]bool{"assertThat": true, "expectThat": true}

// assertion returns the operands an assertion compares, or a reason for a
// constant assertion.
func assertion(f *rules.File, n *sitter.Node) (a, b *sitter.Node, why string) {
	if n.Kind() == "infix_expression" {
		if parts := rules.Named(n); len(parts) == 3 && kotestEqual[f.Text(parts[1])] {
			return parts[0], parts[2], ""
		}
		return nil, nil, ""
	}
	nm, recv := callee(f, n)
	as := args(n)
	if want, ok := constantAsserts[nm]; ok && len(as) >= 1 && f.Text(as[0]) == want {
		return nil, nil, "asserts a constant"
	}
	switch {
	case assertEqual[nm] && len(as) == 3 && as[0].Kind() == "string_literal":
		return as[1], as[2], "" // JUnit 4: message, expected, actual
	case assertEqual[nm] && len(as) >= 2:
		return as[0], as[1], ""
	case nm == "assertThat" && len(as) == 2:
		return as[0], soleArg(f, as[1], matchers), "" // assertThat(a, equalTo(b))
	case fluentEqual[nm] && len(as) == 1:
		return soleArg(f, recv, subjects), as[0], "" // assertThat(a).isEqualTo(b)
	case kotestEqual[nm] && len(as) == 1:
		return recv, as[0], ""
	}
	return nil, nil, ""
}

// soleArg is the one argument of a call of one of names (a matcher's
// expected value, a fluent assertion's subject), or nil.
func soleArg(f *rules.File, call *sitter.Node, names map[string]bool) *sitter.Node {
	if nm, _ := callee(f, call); names[nm] && len(args(call)) == 1 {
		return args(call)[0]
	}
	return nil
}

func tautological(c *rules.Context) {
	for _, f := range c.Files {
		if !f.Test() {
			continue
		}
		rules.Walk(f.Root(), func(n *sitter.Node) bool {
			if n.Kind() != "call_expression" && n.Kind() != "infix_expression" {
				return true
			}
			a, b, why := assertion(f, n)
			if a != nil {
				literal := func(n *sitter.Node) bool { return constant(f, n) && n.Kind() != "call_expression" }
				why = rules.Tautology(a, b, f.Source(), literal, "call_expression", "object_literal")
			}
			if why == "" {
				return true
			}
			text := rules.Norm(f.Text(n))
			c.AtNode(f, n, symbol, "assert:"+text, "`"+text+"` "+why+" and cannot fail", "")
			return false
		})
	}
}

// assertionCall matches the names of assertion calls.
var assertionCall = regexp.MustCompile(`^(?:assert\w*|fail|verify|expect\w*|should\w*)$`)

// calledName is what a call or an infix call (a shouldBe b) calls, or "".
func calledName(f *rules.File, n *sitter.Node) string {
	switch n.Kind() {
	case "call_expression":
		nm, _ := callee(f, n)
		return nm
	case "infix_expression":
		if parts := rules.Named(n); len(parts) == 3 {
			return f.Text(parts[1])
		}
	}
	return ""
}

// threadCall names a call whose lambda runs on another thread, or "".
func threadCall(f *rules.File, call *sitter.Node) string {
	nm, obj := callee(f, call)
	if lambdaArg(call) == nil {
		return ""
	}
	switch {
	case obj == nil && (nm == "thread" || nm == "Thread"):
		return nm + " { }"
	case obj != nil && f.Text(obj) == "GlobalScope" && (nm == "launch" || nm == "async"):
		return "GlobalScope." + nm + " { }"
	case obj != nil && nm == "execute":
		return f.Text(obj) + ".execute { }"
	}
	return ""
}

func lostAsync(c *rules.Context) {
	for _, f := range c.Files {
		if !f.Test() {
			continue
		}
		rules.Walk(f.Root(), func(n *sitter.Node) bool {
			if n.Kind() != "call_expression" {
				return true
			}
			where := threadCall(f, n)
			if where == "" {
				return true
			}
			rules.Walk(lambdaArg(n), func(a *sitter.Node) bool {
				if !assertionCall.MatchString(calledName(f, a)) {
					return true
				}
				text := rules.Norm(f.Text(a))
				c.AtNode(f, a, symbol, "thread:"+text, "`"+text+"` runs inside `"+where+"`, on another thread: its failure does not fail the test", "")
				return false
			})
			return false
		})
	}
}

var codeComments = rules.CodeComments{ProseKinds: []string{"infix_expression"}, Parse: lkt.New().ParseSyntax, Wraps: [][2]string{{"", ""}, {"fun _() {\n", "\n}"}, {"class _ {\n", "\n}"}}, Symbol: symbol}

func commentedOut(c *rules.Context) { rules.CommentedOutCode(c, codeComments) }
