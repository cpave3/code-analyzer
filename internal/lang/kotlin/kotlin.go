// Package kotlin is the Kotlin language adapter, built on Tree-sitter
// (tree-sitter-grammars/tree-sitter-kotlin).
//
// It extracts classes (data, sealed, enum, value, annotation and inner
// classes), interfaces, objects, companion objects and type aliases (nested
// types named Outer.Inner); functions, member functions, extension
// functions, secondary constructors, init blocks and properties with
// accessor bodies as callables; per-callable cognitive and cyclomatic
// complexity, decisions, nesting, length and statements; exact/structural
// fingerprints; name-based references; and a directory-level dependency
// graph from `package` declarations and imports resolved between the
// repository's packages, within a Gradle module or towards the modules it
// depends on.
//
// It does not type-check, resolve overloads, read Java sources, or follow
// fully qualified names written in code.
package kotlin

import (
	"bytes"
	"errors"
	"maps"
	"path"
	"regexp"
	"sort"
	"strings"

	tskt "github.com/tree-sitter-grammars/tree-sitter-kotlin/bindings/go"
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/lang"
	"github.com/cameron/code-evaluator/internal/lang/fingerprint"
	"github.com/cameron/code-evaluator/internal/lang/sitterutil"
	"github.com/cameron/code-evaluator/internal/model"
)

// Adapter implements lang.Adapter for Kotlin.
type Adapter struct{ language *sitter.Language }

// New returns the Kotlin adapter.
func New() *Adapter { return &Adapter{language: sitter.NewLanguage(tskt.Language())} }

func (a *Adapter) ID() string           { return "kotlin" }
func (a *Adapter) Version() string      { return "kt-adapter/2+tree-sitter-kotlin/1.1.0" }
func (a *Adapter) Extensions() []string { return []string{".kt", ".kts"} }

func (a *Adapter) Capabilities() map[lang.Capability]string { return maps.Clone(capabilities) }

var capabilities = map[lang.Capability]string{
	lang.CapSymbols:      "classes (data, sealed, enum, value, annotation, inner), interfaces, objects, companion objects and type aliases (nested as Outer.Inner); functions, member and extension functions (an extension's container is its receiver type), secondary constructors, init blocks and properties with accessor bodies",
	lang.CapComplexity:   "cognitive (SonarSource, as its Kotlin implementation): if/else if/else (an else that is an expression, if (c) a else b, adds nothing), when as a whole, loops, catch, runs of &&/|| and labelled break/continue, nested by lambdas, anonymous and local functions; ?: and ?. add nothing; cyclomatic = 1 + if/loop/catch/when entry (not else)/&&/||/?:; parameters counted without the extension receiver, default-valued ones included",
	lang.CapFingerprints: "exact token text and structural kinds (identifiers/literals abstracted), comments ignored",
	lang.CapDependencies: "directory-level graph: an import links to the directories of its package that declare the imported name (a wildcard import: a name the file references), and a file to the other directories of its own package whose top-level names it references; within a Gradle module or towards modules it depends on (project(\":x\"), transitive); packages not declared in the repository are external; test files excluded",
	lang.CapReferences:   "name-based identifier references, including $name in string templates; member access recorded as object.Name; no type resolution",
}

func (a *Adapter) Limits() []string {
	return []string{
		"no type checking or overload resolution: references are matched by name",
		"Java sources are not read: an import of a package declared only in Java is external, and Kotlin used from Java adds no edge",
		"graph edges come from imports and same-package names: fully qualified names written in code are not followed; a wildcard import or a same-package reference counts only names the file references, and an import of a declared package whose name is not a top-level class, object, function or type alias (a top-level property, generated code) links to every directory of that package",
		"Gradle modules are directories with a build.gradle(.kts); dependencies are read from project(\":path\") in that file, leaving out comments, strings, test configurations (testImplementation ...) and test source set blocks (commonTest { } ...); a module that uses type-safe project accessors (projects.x) is not restricted, and projectDir remapping in settings.gradle(.kts), convention plugins and composite builds are not read",
		"graph units are directories; directory cycles inside a module are legal in Kotlin and indicate coupling, not build errors",
		"lambdas, anonymous objects and local functions are measured as part of their enclosing callable; script (.kts) top-level statements are not measured as a callable",
		"test files are told by path: Gradle test source sets (src/test, src/androidTest, src/*Test, src/test*) and *Test.kt, *Tests.kt and *Spec.kt names, so a production file named *Spec.kt is classified as a test",
		"grammar gaps of tree-sitter-kotlin 1.1.0: an annotation class without a body after an annotation (@Retention(...) annotation class X) parses as an expression, which is recognised as the class; an empty collection literal ([]) as an annotation parameter default, `fun interface`, a one-line body that holds a property (`object O { val x = 1 }`) and some enum entries with arguments or bodies on one line are parse errors; such files are reported and their symbols left out of duplication",
	}
}

// testPathRe classifies Gradle test source sets (src/test, src/androidTest,
// src/jvmTest, src/testFixtures ...) and *Test, *Tests and *Spec files.
var testPathRe = regexp.MustCompile(`(^|/)src/(?:[a-z][A-Za-z0-9]*Test|test(?:[A-Z][A-Za-z0-9]*)?)/|[^/]*(?:Test|Tests|Spec)\.kts?$`)

func (a *Adapter) IsTestPath(p string) bool { return testPathRe.MatchString(p) }

// PackageOf is the file's directory. A Kotlin package need not match its
// directory, but the declared package cannot be read from a path, and in
// practice (Gradle source sets, the coding conventions) the files of one
// directory are one package. The directory also keeps two source sets of
// one package (commonMain and jvmMain, main and another module) apart, so
// symbol keys, architecture rules (written as directory globs, as for Go and
// C#) and churn grouping see the units a build sees. Symbol keys still carry
// the declared package, so two packages in one directory do not collide.
func (a *Adapter) PackageOf(p string) string { return path.Dir(p) }

var generatedRe = regexp.MustCompile(`(?i)<auto-generated|auto-generated|// *generated by|@generated|code generated .* do not edit`)

// ParseSyntax returns the Tree-sitter syntax tree (lang.SyntaxParser).
func (a *Adapter) ParseSyntax(src []byte) (*sitter.Tree, error) {
	return sitterutil.Parse(a.language, src)
}

// Parse parses Kotlin source.
func (a *Adapter) Parse(src []byte) (*model.ParsedFile, error) {
	tree, err := sitterutil.Parse(a.language, src)
	if err != nil {
		return nil, err
	}
	defer tree.Close()
	root := tree.RootNode()
	pf := &model.ParsedFile{Refs: map[string]int{}, Lines: bytes.Count(src, []byte{'\n'}) + 1}
	head := src
	if len(head) > 600 {
		head = head[:600]
	}
	pf.Generated = generatedRe.Match(head)
	p := &fileParser{src: src, pf: pf, errs: sitterutil.Errors{Language: "kotlin"}}
	if root.HasError() {
		p.errs.Collect(root)
		pf.ParseErrors = p.errs.Diags
	}
	p.topLevel(root)
	p.refs(root)
	sort.SliceStable(pf.Symbols, func(i, j int) bool { return pf.Symbols[i].StartLine < pf.Symbols[j].StartLine })
	return pf, nil
}

type fileParser struct {
	src  []byte
	pf   *model.ParsedFile
	errs sitterutil.Errors
	spec *sitterutil.CognitiveSpec
}

var line, endLine = sitterutil.Line, sitterutil.EndLine

func (p *fileParser) text(n *sitter.Node) string {
	if n == nil {
		return ""
	}
	return n.Utf8Text(p.src)
}

// topLevel walks a source file: package, imports and declarations.
func (p *fileParser) topLevel(root *sitter.Node) {
	for i := uint(0); i < root.NamedChildCount(); i++ {
		c := root.NamedChild(i)
		switch c.Kind() {
		case "package_header":
			if p.pf.PackageName == "" {
				p.pf.PackageName = p.text(firstOf(c, "qualified_identifier", "identifier"))
			}
		case "import":
			p.importDecl(c)
		case "annotated_expression", "infix_expression":
			if name := MisparsedAnnotationClass(c, p.src); name != "" {
				p.pf.Symbols = append(p.pf.Symbols, model.Symbol{Name: name, Kind: model.KindType, Exported: true,
					StartLine: line(c), EndLine: endLine(c), Signature: "annotation class"})
			}
		default:
			p.declaration(c, "", true, false)
		}
	}
}

func (p *fileParser) importDecl(n *sitter.Node) {
	imp := model.Import{Line: line(n), Path: p.text(firstOf(n, "qualified_identifier", "identifier"))}
	alias := false
	for i := uint(0); i < n.ChildCount(); i++ {
		switch c := n.Child(i); {
		case c.Kind() == "*":
			imp.Path += ".*"
		case c.Kind() == "as":
			alias = true
		case alias && c.Kind() == "identifier":
			imp.Name = p.text(c)
		}
	}
	if imp.Path != "" {
		p.pf.Imports = append(p.pf.Imports, imp)
	}
}

// firstOf is n's first named child of one of kinds, or nil.
func firstOf(n *sitter.Node, kinds ...string) *sitter.Node {
	for i := uint(0); n != nil && i < n.NamedChildCount(); i++ {
		c := n.NamedChild(i)
		for _, k := range kinds {
			if c.Kind() == k {
				return c
			}
		}
	}
	return nil
}

// Modifiers reports the modifier words (visibility, class, member, function,
// inheritance, property, platform modifiers) a declaration carries.
func Modifiers(n *sitter.Node, src []byte) map[string]bool {
	out := map[string]bool{}
	mods := firstOf(n, "modifiers")
	for i := uint(0); mods != nil && i < mods.NamedChildCount(); i++ {
		if m := mods.NamedChild(i); m.Kind() != "annotation" {
			out[m.Utf8Text(src)] = true
		}
	}
	return out
}

// Annotated reports whether a declaration carries an annotation, also one
// the grammar detached from it (see DetachedAnnotation).
func Annotated(n *sitter.Node) bool {
	if mods := firstOf(n, "modifiers"); mods != nil && firstOf(mods, "annotation") != nil {
		return true
	}
	prev := n.PrevNamedSibling()
	for prev != nil && sitterutil.IsComment(prev.Kind()) {
		prev = prev.PrevNamedSibling()
	}
	d := DetachedAnnotation(prev)
	return d != nil && d.Id() == n.Id()
}

// declarationKinds are the top-level and member declarations.
var declarationKinds = sitterutil.Kinds("function_declaration", "class_declaration", "object_declaration", "property_declaration", "type_alias")

// DetachedAnnotation is the declaration an annotation with one argument
// belongs to when the grammar read it as an annotated parenthesized
// expression followed by the declaration (it does so for `@Suppress("X")`
// before a top-level `fun` without other modifiers), or nil when n is not
// such an expression.
func DetachedAnnotation(n *sitter.Node) *sitter.Node {
	if n == nil || n.Kind() != "annotated_expression" {
		return nil
	}
	parts := named(n)
	if len(parts) != 2 || parts[0].Kind() != "annotation" || firstOf(parts[0], "constructor_invocation") != nil || parts[1].Kind() != "parenthesized_expression" {
		return nil
	}
	next := n.NextNamedSibling()
	for next != nil && sitterutil.IsComment(next.Kind()) {
		next = next.NextNamedSibling()
	}
	if next == nil || !declarationKinds[next.Kind()] {
		return nil
	}
	return next
}

// declaration records a declaration of a file, class body or object.
// container is the enclosing type ("" at top level), visible whether the
// enclosing types are visible outside their file, iface whether the
// container is an interface (its members are public).
func (p *fileParser) declaration(n *sitter.Node, container string, visible, iface bool) {
	private := Modifiers(n, p.src)["private"]
	exported := visible && !private
	switch n.Kind() {
	case "class_declaration", "object_declaration", "companion_object", "type_alias":
		p.typeDecl(n, container, exported)
		return
	case "function_declaration", "property_declaration":
		exported = exported || iface && !private
	case "anonymous_initializer":
		exported = false
	}
	if callableBody(n) == nil {
		return // abstract and interface functions, plain properties
	}
	name, owner := callableName(n, p.src), container
	if recv := Receiver(n); recv != nil && container == "" {
		owner = baseType(p.text(recv)) // a top-level extension: its receiver
	}
	p.callable(n, name, owner, exported)
}

// callableBody is what a callable declaration's metrics measure: a
// function's body, a constructor's or init block's block, a property with
// accessor bodies as a whole; nil for a declaration without one.
func callableBody(n *sitter.Node) *sitter.Node {
	switch n.Kind() {
	case "function_declaration":
		return firstOf(n, "function_body")
	case "property_declaration":
		if accessorBody(n) {
			return n
		}
	case "secondary_constructor":
		if b := firstOf(n, "block"); b != nil {
			return b
		}
		if d := firstOf(n, "constructor_delegation_call"); d != nil {
			return d // constructor(...) : this(...) without a body
		}
		return n
	case "anonymous_initializer":
		return firstOf(n, "block")
	}
	return nil
}

// callableName names a callable declaration: its name, a property's name,
// or constructor and init.
func callableName(n *sitter.Node, src []byte) string {
	switch n.Kind() {
	case "property_declaration":
		return PropertyName(n, src)
	case "secondary_constructor":
		return "constructor"
	case "anonymous_initializer":
		return "init"
	}
	return text(n.ChildByFieldName("name"), src)
}

// signature is a callable's parameter list as written, after an
// extension's receiver ("" without parameters).
func signature(n *sitter.Node, src []byte) string {
	params := firstOf(n, "function_value_parameters")
	if params == nil {
		return ""
	}
	sig := strings.Join(strings.Fields(text(params, src)), " ")
	if recv := Receiver(n); recv != nil {
		sig = strings.Join(strings.Fields(text(recv, src)), "") + "." + sig
	}
	return sig
}

// MisparsedAnnotationClass is the name of `annotation class Name` that the
// grammar read as an annotated infix expression (it does so for a
// body-less annotation class after an annotation such as @Retention), or
// "" for anything else.
func MisparsedAnnotationClass(n *sitter.Node, src []byte) string {
	for n != nil && n.Kind() == "annotated_expression" {
		n = firstOf(n, "infix_expression", "annotated_expression")
	}
	if n == nil || n.Kind() != "infix_expression" {
		return ""
	}
	parts := named(n)
	if len(parts) != 3 || text(parts[0], src) != "annotation" || text(parts[1], src) != "class" || parts[2].Kind() != "identifier" {
		return ""
	}
	return text(parts[2], src)
}

// Receiver is an extension function's receiver type, or nil.
func Receiver(fn *sitter.Node) *sitter.Node {
	name := fn.ChildByFieldName("name")
	var recv *sitter.Node
	for i := uint(0); i < fn.ChildCount(); i++ {
		c := fn.Child(i)
		if name != nil && c.StartByte() >= name.StartByte() {
			break
		}
		switch c.Kind() {
		case "user_type", "nullable_type", "parenthesized_type", "function_type", "non_nullable_type":
			recv = c
		case ".":
			if recv != nil {
				return recv
			}
		}
	}
	return nil
}

// baseType is a type's name without type arguments, nullability or package:
// kotlin.collections.List<T>? is List.
func baseType(t string) string {
	t = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(t), "?"))
	t = strings.TrimSuffix(strings.TrimPrefix(t, "("), ")")
	if i := strings.Index(t, "<"); i >= 0 {
		t = t[:i]
	}
	if i := strings.LastIndex(t, "."); i >= 0 {
		t = t[i+1:]
	}
	return strings.TrimSpace(t)
}

// PropertyName is the name a property declares ("" for a destructuring
// declaration).
func PropertyName(n *sitter.Node, src []byte) string {
	if v := firstOf(n, "variable_declaration"); v != nil {
		return text(firstOf(v, "identifier"), src)
	}
	return ""
}

// accessorBody reports whether a property has a getter or setter with a
// body (a plain or delegated property has none and is not a callable).
func accessorBody(n *sitter.Node) bool {
	for _, k := range []string{"getter", "setter"} {
		if a := firstOf(n, k); a != nil && firstOf(a, "function_body") != nil {
			return true
		}
	}
	return false
}

// TypeKind names a type declaration's kind: class, data class, interface,
// object, companion object, typealias ...
func TypeKind(n *sitter.Node, src []byte) string {
	switch n.Kind() {
	case "object_declaration":
		return "object"
	case "companion_object":
		return "companion object"
	case "type_alias":
		return "typealias"
	}
	for i := uint(0); i < n.ChildCount(); i++ {
		if n.Child(i).Kind() == "interface" {
			return "interface"
		}
	}
	mods := firstOf(n, "modifiers")
	for i := uint(0); mods != nil && i < mods.NamedChildCount(); i++ {
		if m := mods.NamedChild(i); m.Kind() == "class_modifier" {
			return m.Utf8Text(src) + " class"
		}
	}
	return "class"
}

// TypeName is the name a type declaration declares (a companion object
// without one is Companion).
func TypeName(n *sitter.Node, src []byte) string {
	switch n.Kind() {
	case "type_alias":
		return text(n.ChildByFieldName("type"), src)
	case "companion_object":
		if nm := n.ChildByFieldName("name"); nm != nil {
			return nm.Utf8Text(src)
		}
		return "Companion"
	}
	return text(n.ChildByFieldName("name"), src)
}

// text is a node's source text, "" for nil.
func text(n *sitter.Node, src []byte) string {
	if n == nil {
		return ""
	}
	return n.Utf8Text(src)
}

// Body is a type declaration's class or enum body, or nil.
func Body(n *sitter.Node) *sitter.Node { return firstOf(n, "class_body", "enum_class_body") }

func (p *fileParser) typeDecl(n *sitter.Node, container string, exported bool) {
	if n.Kind() != "companion_object" && n.ChildByFieldName("name") == nil && n.ChildByFieldName("type") == nil {
		return // an error region
	}
	name := TypeName(n, p.src)
	if container != "" {
		name = container + "." + name
	}
	kind := TypeKind(n, p.src)
	body := Body(n)
	var fb fingerprint.Builder
	for _, m := range named(body) {
		if nm := memberName(m, p.src); nm != "" {
			fb.Add(nm, "ID")
		}
	}
	p.pf.Symbols = append(p.pf.Symbols, model.Symbol{Name: name, Kind: model.KindType, Exported: exported, StartLine: line(n), EndLine: endLine(n),
		ExactFP: fb.Exact(), StructFP: fb.Struct(), Tokens: fb.Tokens(), Signature: kind, InErrorRegion: p.errs.In(line(n), endLine(n))})
	for _, m := range named(body) {
		p.declaration(m, name, exported, kind == "interface")
	}
}

// memberName is the name a class member declares, or "".
func memberName(m *sitter.Node, src []byte) string {
	switch m.Kind() {
	case "function_declaration", "class_declaration", "object_declaration":
		return text(m.ChildByFieldName("name"), src)
	case "companion_object", "type_alias":
		return TypeName(m, src)
	case "property_declaration":
		return PropertyName(m, src)
	case "enum_entry":
		return text(firstOf(m, "identifier"), src)
	}
	return ""
}

// named are a node's named children, comments left out.
var named = sitterutil.Named

// callable records a callable symbol: decl spans its lines; its body
// (callableBody) is measured.
func (p *fileParser) callable(decl *sitter.Node, name, container string, exported bool) {
	params, body := firstOf(decl, "function_value_parameters"), callableBody(decl)
	sym := model.Symbol{Name: name, Container: container, Kind: model.KindMethod, Exported: exported, StartLine: line(decl), EndLine: endLine(decl), Signature: signature(decl, p.src)}
	if container == "" {
		sym.Kind = model.KindFunction
	}
	var fb fingerprint.Builder
	if params != nil {
		p.tokens(params, &fb)
	}
	p.tokens(body, &fb)
	sym.ExactFP, sym.StructFP, sym.Tokens, sym.MinHash = fb.Exact(), fb.Struct(), fb.Tokens(), fb.MinHash()
	m := &model.Metrics{Lines: sym.EndLine - sym.StartLine + 1, Params: ParamCount(params)}
	sitterutil.Measure(body, 0, m, measureSpec)
	m.Statements = Statements(body)
	if p.spec == nil {
		p.spec = CognitiveSpec(p.src)
	}
	m.Cognitive = sitterutil.Cognitive(body, p.src, name, p.spec)
	m.Cyclomatic = 1 + m.Decisions
	sym.Metrics = m
	sym.InErrorRegion = p.errs.In(sym.StartLine, sym.EndLine)
	p.pf.Symbols = append(p.pf.Symbols, sym)
}

// ParamCount is the number of value parameters. An extension's receiver is
// not one of them; a parameter with a default value is counted, as C#
// counts optional parameters, since every caller can pass it.
func ParamCount(list *sitter.Node) int {
	n := 0
	for _, c := range named(list) {
		if c.Kind() == "parameter" {
			n++
		}
	}
	return n
}

// keywords the grammar parses as identifiers.
var keywords = map[string]bool{"true": true, "false": true, "null": true, "break": true, "continue": true}

// Keyword reports whether an identifier's text is a keyword the grammar
// reads as an identifier (true, false, null, break, continue).
func Keyword(text string) bool { return keywords[text] }

var literalKinds = map[string]bool{"string_literal": true, "multiline_string_literal": true, "number_literal": true,
	"float_literal": true, "character_literal": true}

func (p *fileParser) tokens(n *sitter.Node, fb *fingerprint.Builder) {
	kind := n.Kind()
	if sitterutil.IsComment(kind) {
		return
	}
	if literalKinds[kind] {
		fb.Add(p.text(n), "LIT")
		return
	}
	if n.ChildCount() == 0 {
		switch t := p.text(n); {
		case kind == "identifier" && keywords[t] && t != "break" && t != "continue":
			fb.Add(t, "LIT")
		case kind == "identifier" && !keywords[t]:
			fb.Add(t, "ID")
		default:
			fb.Add(t, kind)
		}
		return
	}
	for i := uint(0); i < n.ChildCount(); i++ {
		p.tokens(n.Child(i), fb)
	}
}

// IfBranches are an if expression's consequence and alternative (nil when
// absent): the first code after the condition, and the first after else.
func IfBranches(n *sitter.Node) (cons, alt *sitter.Node) {
	cond := n.ChildByFieldName("condition")
	if cond == nil {
		return nil, nil
	}
	sawElse := false
	for i := uint(0); i < n.ChildCount(); i++ {
		c := n.Child(i)
		switch {
		case c.StartByte() <= cond.StartByte():
		case c.Kind() == "else":
			sawElse = true
		case !c.IsNamed() || sitterutil.IsComment(c.Kind()):
		case !sawElse && cons == nil:
			cons = c
		case sawElse && alt == nil:
			alt = c
		}
	}
	return cons, alt
}

// Callee is what a call expression calls (its first child).
func Callee(call *sitter.Node) *sitter.Node {
	if call.NamedChildCount() == 0 {
		return nil
	}
	return call.NamedChild(0)
}

// LabelledJump reports a break or continue to a label (break@outer).
func LabelledJump(n *sitter.Node, src []byte) bool {
	if n.Kind() != "labeled_expression" || n.NamedChildCount() == 0 {
		return false
	}
	l := n.NamedChild(0)
	return l.Kind() == "label" && (l.Utf8Text(src) == "break@" || l.Utf8Text(src) == "continue@")
}

// elseIf reports an if that is another if's alternative.
func elseIf(n *sitter.Node) bool {
	par := n.Parent()
	if n.Kind() != "if_expression" || par == nil || par.Kind() != "if_expression" {
		return false
	}
	_, alt := IfBranches(par)
	return alt != nil && alt.Id() == n.Id()
}

// cognitiveSpec is Kotlin for cognitive complexity. `when` counts once as a
// whole, like switch. Lambdas, anonymous functions and local functions
// (also the methods of an object expression) raise the nesting. A break or
// continue to a label adds 1; return@label does not, since it leaves the
// lambda as return leaves a function, and the definition exempts return.
// Elvis (?:) and safe calls (?.) are not branches the definition counts.
var cognitiveSpec = &sitterutil.CognitiveSpec{
	If:        "if_expression",
	Nesting:   sitterutil.Kinds("when_expression", "for_statement", "while_statement", "do_while_statement", "catch_block"),
	Functions: sitterutil.Kinds("lambda_literal", "anonymous_function", "function_declaration"),
	Jump:      func(*sitter.Node) bool { return false }, // see CognitiveSpec
	Logical:   func(n *sitter.Node) string { return sitterutil.Operator(n, "&&", "||") },
	Call:      "call_expression", Parens: "parenthesized_expression",
	Branches: IfBranches, Callee: Callee,
	// An else that is an expression (if (c) a else b, Kotlin's ternary) is
	// not charged, as in SonarSource's Kotlin implementation, which charges
	// an if expression's else only when it is a block or another if.
	ElseCharged: func(alt *sitter.Node) bool { return alt.Kind() == "block" },
}

// CognitiveSpec is the spec for one file's source: telling a labelled jump
// needs the label's text.
func CognitiveSpec(src []byte) *sitterutil.CognitiveSpec {
	spec := *cognitiveSpec
	spec.Jump = func(n *sitter.Node) bool { return LabelledJump(n, src) }
	return &spec
}

var nestingKinds = sitterutil.Kinds("if_expression", "for_statement", "while_statement", "do_while_statement", "when_expression",
	"catch_block", "lambda_literal", "anonymous_function", "function_declaration")

var measureSpec = &sitterutil.MeasureSpec{
	Decision: func(n *sitter.Node) bool {
		switch n.Kind() {
		case "if_expression", "for_statement", "while_statement", "do_while_statement", "catch_block":
			return true
		case "when_entry":
			return n.ChildByFieldName("condition") != nil // not the else entry
		}
		return sitterutil.LogicalOp(n, "&&", "||", "?:")
	},
	Statement: func(string) bool { return false }, // counted by statements
	Nests:     Nests,
}

// Nests reports a node that opens a nesting level: an if (not an else-if),
// a loop, when, catch, lambda, anonymous or local function.
func Nests(n *sitter.Node) bool { return nestingKinds[n.Kind()] && !elseIf(n) }

// Statements counts the statements of a body's blocks and lambdas; an
// expression body is one.
func Statements(body *sitter.Node) int {
	n := 0
	if body.Kind() == "function_body" && firstOf(body, "block") == nil {
		n++
	}
	sitterutil.Walk(body, func(c *sitter.Node) bool {
		switch c.Kind() {
		case "block", "lambda_literal":
			for _, s := range named(c) {
				if s.Kind() != "lambda_parameters" && s.Kind() != "label" {
					n++
				}
			}
		}
		return true
	})
	return n
}

// refs records name-based identifier uses, skipping declaration names,
// imports, the package header, comments and keywords; `$name` in a string
// template is a use.
func (p *fileParser) refs(root *sitter.Node) {
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		switch k := n.Kind(); {
		case sitterutil.IsComment(k), k == "import", k == "package_header", k == "label":
			return
		case k == "string_literal" || k == "multiline_string_literal":
			for _, name := range TemplateNames(n, p.src) {
				p.pf.Refs[name]++
			}
		case k == "navigation_expression":
			if obj := p.member(n); obj != nil {
				visit(obj)
			}
			return
		case k == "identifier":
			if t := p.text(n); !keywords[t] && !DeclaredName(n) {
				p.pf.Refs[t]++
			}
			return
		}
		for i := uint(0); i < n.ChildCount(); i++ {
			visit(n.Child(i))
		}
	}
	visit(root)
}

// member records a navigation's member name, and object.Name when the
// object is a plain name; it returns the object, whose uses are visited.
func (p *fileParser) member(n *sitter.Node) *sitter.Node {
	obj, name := Navigation(n)
	if name == nil {
		return obj
	}
	if obj.Kind() == "identifier" && !keywords[p.text(obj)] {
		p.pf.Refs[p.text(obj)+"."+p.text(name)]++
	}
	p.pf.Refs[p.text(name)]++
	return obj
}

// Navigation is a navigation expression's object and member name.
func Navigation(n *sitter.Node) (obj, name *sitter.Node) {
	if n.NamedChildCount() < 2 {
		return nil, nil
	}
	return n.NamedChild(0), n.NamedChild(n.NamedChildCount() - 1)
}

// declNames are the declaration kinds whose name field declares the name.
var declNames = sitterutil.Kinds("class_declaration", "object_declaration", "companion_object", "function_declaration")

// DeclaredName reports whether an identifier is the name a declaration
// declares (a class, object, function, type alias, property, variable,
// parameter, enum entry or lambda parameter), not a use of it.
func DeclaredName(n *sitter.Node) bool {
	par := n.Parent()
	if par == nil {
		return false
	}
	switch k := par.Kind(); {
	case declNames[k]:
		nm := par.ChildByFieldName("name")
		return nm != nil && nm.StartByte() == n.StartByte()
	case k == "type_alias":
		nm := par.ChildByFieldName("type")
		return nm != nil && nm.StartByte() == n.StartByte()
	case k == "variable_declaration", k == "parameter", k == "class_parameter", k == "enum_entry", k == "type_parameter":
		first := firstOf(par, "identifier")
		return first != nil && first.StartByte() == n.StartByte()
	case k == "catch_block":
		first := firstOf(par, "identifier")
		return first != nil && first.StartByte() == n.StartByte()
	case k == "return_expression":
		lbl := par.ChildByFieldName("label") // return@label names the lambda; the value is a use
		return lbl != nil && lbl.StartByte() == n.StartByte()
	}
	return false
}

// templateRe matches a $name reference in string template text.
var templateRe = regexp.MustCompile(`\$([A-Za-z_][A-Za-z0-9_]*)`)

// TemplateNames are the names a string literal's `$name` templates
// reference. The grammar reads them as string content, so they are found
// in the text of each run of content (escapes, such as \$, end a run).
func TemplateNames(lit *sitter.Node, src []byte) []string {
	var out []string
	var run strings.Builder
	flush := func() {
		for _, m := range templateRe.FindAllStringSubmatch(run.String(), -1) {
			out = append(out, m[1])
		}
		run.Reset()
	}
	for i := uint(0); i < lit.ChildCount(); i++ {
		c := lit.Child(i)
		if c.Kind() == "string_content" {
			run.WriteString(c.Utf8Text(src))
			continue
		}
		if c.Kind() == "interpolation" && c.ChildCount() == 2 && c.Child(0).Kind() == "$" {
			out = append(out, c.Child(1).Utf8Text(src))
		}
		flush()
	}
	flush()
	return out
}

// BuildGraph builds the directory graph. An import `a.b.C` links its file's
// directory to the directories declaring package a.b that declare C at top
// level (every directory of a.b when none does: a top-level property, a Java
// or generated declaration); `a.b.*` links to those of a.b's directories
// that declare a name the file references. A file also links to the other
// directories of its own package whose top-level names it references and
// its own directory does not declare (no import is needed within a
// package). Edges are kept within a Gradle module or towards modules it
// depends on, transitively.
func (a *Adapter) BuildGraph(in lang.GraphInput) (*lang.Graph, []model.Diagnostic) {
	g := lang.NewGraph()
	g.Note = "Kotlin directories linked by imports to the directories of the imported package that declare the imported name (wildcards and same-package references: names the file references), within a Gradle module or towards modules it depends on (project(\":x\"), transitive); packages not declared in the repository are external"
	inGraph := func(f lang.GraphFile) bool {
		return (f.Class == model.ClassSource || f.Class == model.ClassGenerated) && f.Parsed != nil
	}
	pk := packages{dirs: map[string]map[string]bool{}, names: map[string]map[string]bool{}}
	for _, f := range in.Files {
		if !inGraph(f) {
			continue
		}
		g.Nodes[path.Dir(f.Path)] = true
		pk.add(f)
	}
	mods, diags := readModules(in)
	for _, f := range in.Files {
		if inGraph(f) {
			pk.link(g, mods, f)
		}
	}
	return g, diags
}

// link adds a file's edges: to the directories its imports resolve to
// (external packages for the others), and to the other directories of its
// own package whose names it uses.
func (pk *packages) link(g *lang.Graph, mods *modules, f lang.GraphFile) {
	from := path.Dir(f.Path)
	edge := func(to string, line int) {
		if mods.allows(from, to) {
			g.AddEdge(from, to, model.Location{File: f.Path, Line: line})
		}
	}
	for _, imp := range f.Parsed.Imports {
		targets, ok := pk.resolve(imp.Path, f.Parsed)
		if !ok {
			if g.External[from] == nil {
				g.External[from] = map[string]bool{}
			}
			g.External[from][externalPackage(imp.Path)] = true
		}
		for _, to := range targets {
			edge(to, imp.Line)
		}
	}
	for _, to := range pk.samePackage(from, f.Parsed) {
		edge(to, 1)
	}
}

// packages are the repository's packages: the directories declaring each,
// and the top-level names each declares there.
type packages struct {
	dirs  map[string]map[string]bool // package -> directories
	names map[string]map[string]bool // package|dir -> top-level names
}

func (pk *packages) add(f lang.GraphFile) {
	pkg, dir := f.Parsed.PackageName, path.Dir(f.Path)
	if pk.dirs[pkg] == nil {
		pk.dirs[pkg] = map[string]bool{}
	}
	pk.dirs[pkg][dir] = true
	k := pkg + "|" + dir
	if pk.names[k] == nil {
		pk.names[k] = map[string]bool{}
	}
	for _, s := range f.Parsed.Symbols {
		switch {
		case s.Kind == model.KindType && !strings.Contains(s.Name, "."):
			pk.names[k][s.Name] = true
		case s.Kind == model.KindFunction:
			pk.names[k][s.Name] = true
		case s.Kind == model.KindMethod && strings.Contains(s.Signature, ".("):
			pk.names[k][s.Name] = true // a top-level extension function, imported by name
		}
	}
}

// resolve finds the directories an import links to; ok is false when no
// package of the repository is a prefix of it.
func (pk *packages) resolve(imp string, f *model.ParsedFile) (dirs []string, ok bool) {
	wild := strings.HasSuffix(imp, ".*")
	segs := strings.Split(strings.TrimSuffix(imp, ".*"), ".")
	limit := len(segs) - 1 // the last segment is a name
	if wild {
		limit = len(segs)
	}
	for n := limit; n >= 1; n-- {
		pkg := strings.Join(segs[:n], ".")
		if len(pk.dirs[pkg]) == 0 {
			continue
		}
		var matched, all []string
		for dir := range pk.dirs[pkg] {
			all = append(all, dir)
			names := pk.names[pkg+"|"+dir]
			switch {
			case wild && n == len(segs):
				if referencesAny(f, names) {
					matched = append(matched, dir)
				}
			case names[segs[n]]:
				matched = append(matched, dir)
			}
		}
		if wild && n == len(segs) {
			all = nil // a wildcard links only where a referenced name is
		}
		if len(matched) == 0 {
			matched = all
		}
		sort.Strings(matched)
		return matched, true
	}
	return nil, false
}

func referencesAny(f *model.ParsedFile, names map[string]bool) bool {
	for n := range names {
		if f.Refs[n] > 0 {
			return true
		}
	}
	return false
}

// samePackage are the other directories of a file's package whose top-level
// names the file references while its own directory declares none of them.
func (pk *packages) samePackage(from string, f *model.ParsedFile) []string {
	own := pk.names[f.PackageName+"|"+from]
	var out []string
	for dir := range pk.dirs[f.PackageName] {
		if dir == from {
			continue
		}
		for n := range pk.names[f.PackageName+"|"+dir] {
			if f.Refs[n] > 0 && !own[n] {
				out = append(out, dir)
				break
			}
		}
	}
	sort.Strings(out)
	return out
}

// externalPackage is the package an external import names: the segments
// before the first capitalised one (a class), or without its last segment
// (a top-level function or property); a wildcard names its package.
func externalPackage(imp string) string {
	if p, ok := strings.CutSuffix(imp, ".*"); ok {
		return p
	}
	segs := strings.Split(imp, ".")
	for i, s := range segs {
		if s != "" && s[0] >= 'A' && s[0] <= 'Z' {
			if i == 0 {
				return imp
			}
			return strings.Join(segs[:i], ".")
		}
	}
	if len(segs) == 1 {
		return imp
	}
	return strings.Join(segs[:len(segs)-1], ".")
}

// modules maps directories to Gradle modules and the modules each depends
// on, transitively.
type modules struct {
	dirs  []string                   // module directories, longest first
	reach map[string]map[string]bool // module -> modules it depends on (transitive)
	open  map[string]bool            // modules whose dependencies are not all read
}

var errNoReader = errors.New("no reader for build files")

// gradleRoot is the directory of the outermost settings.gradle(.kts), from
// which project paths (":a:b") are resolved ("." without one).
func gradleRoot(paths []string) string {
	root, depth := ".", -1
	for _, p := range paths {
		if b := path.Base(p); b == "settings.gradle" || b == "settings.gradle.kts" {
			dir := path.Dir(p)
			d := strings.Count(dir, "/") + 1
			if dir == "." {
				d = 0
			}
			if depth < 0 || d < depth {
				root, depth = dir, d
			}
		}
	}
	return root
}

// buildFile reports a module's build script (not one under buildSrc or a
// build output directory).
func buildFile(p string) bool {
	b := path.Base(p)
	return (b == "build.gradle" || b == "build.gradle.kts") && !strings.Contains("/"+p, "/buildSrc/") && !strings.Contains("/"+p, "/build/")
}

func readModules(in lang.GraphInput) (*modules, []model.Diagnostic) {
	ms := &modules{reach: map[string]map[string]bool{}, open: map[string]bool{}}
	root := gradleRoot(in.AllPaths)
	direct := map[string][]string{}
	var diags []model.Diagnostic
	for _, p := range in.AllPaths {
		if !buildFile(p) {
			continue
		}
		dir := path.Dir(p)
		ms.dirs = append(ms.dirs, dir)
		var data []byte
		err := errNoReader
		if in.ReadFile != nil {
			data, err = in.ReadFile(p)
		}
		if err != nil {
			diags = append(diags, model.Diagnostic{Severity: model.SevWarning, Code: "gradle_unreadable", Message: err.Error(), File: p, Language: "kotlin"})
			ms.open[dir] = true
			continue
		}
		direct[dir], ms.open[dir] = projectDeps(data, root)
	}
	sort.Slice(ms.dirs, func(i, j int) bool { return len(ms.dirs[i]) > len(ms.dirs[j]) })
	var walk func(from, m string)
	walk = func(from, m string) {
		for _, d := range direct[m] {
			if !ms.reach[from][d] {
				ms.reach[from][d] = true
				walk(from, d)
			}
		}
	}
	for _, d := range ms.dirs {
		ms.reach[d] = map[string]bool{}
		walk(d, d)
	}
	return ms, diags
}

// allows reports whether code in from may depend on code in to: the same
// module, a module it depends on, a module whose dependencies are not all
// read, or either outside any module.
func (ms *modules) allows(from, to string) bool {
	a, b := lang.Owner(ms.dirs, from), lang.Owner(ms.dirs, to)
	return a == "" || b == "" || a == b || ms.reach[a][b] || ms.open[a]
}
