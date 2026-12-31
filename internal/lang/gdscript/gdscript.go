// Package gdscript is the GDScript (Godot 4) language adapter, built on
// Tree-sitter (prestonknopp/tree-sitter-gdscript).
//
// The unit is the script file. It extracts the script class a class_name
// declares, inner classes (Outer.Inner), signals, enums and constants;
// functions, static functions, constructors (_init) and properties with
// get/set bodies as callables, with cognitive and cyclomatic complexity,
// decisions, nesting, length and statements; exact/structural fingerprints;
// name-based references; and a file graph from res:// paths in extends,
// preload() and load(), uses of a class_name another script of the project
// declares, and autoload singletons named in project.godot.
//
// It does not infer types, read scenes (.tscn) or follow dynamic load paths.
package gdscript

import (
	"bytes"
	"maps"
	"regexp"
	"sort"

	tsgd "github.com/prestonknopp/tree-sitter-gdscript/bindings/go"
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/lang"
	"github.com/cameron/code-evaluator/internal/lang/sitterutil"
	"github.com/cameron/code-evaluator/internal/model"
)

// Adapter implements lang.Adapter for GDScript.
type Adapter struct{ language *sitter.Language }

// New returns the GDScript adapter.
func New() *Adapter { return &Adapter{language: sitter.NewLanguage(tsgd.Language())} }

func (a *Adapter) ID() string           { return "gdscript" }
func (a *Adapter) Version() string      { return "gd-adapter/1+tree-sitter-gdscript/6.1.0" }
func (a *Adapter) Extensions() []string { return []string{".gd"} }

func (a *Adapter) Capabilities() map[lang.Capability]string { return maps.Clone(capabilities) }

var capabilities = map[lang.Capability]string{
	lang.CapSymbols:      "the script class a class_name declares, inner classes (nested as Outer.Inner), enums, and signals and constants (non-callable symbols of kind type, signature signal or const); functions, static functions, constructors (_init) and properties with get/set bodies; a name starting with _ is private",
	lang.CapComplexity:   "cognitive (SonarSource): if, each elif and else at the if's level, match as a whole (a switch), for, while, the ternary (x if c else y), runs of like boolean operators (and is &&, or is ||, so `a and b && c` is one run), direct recursion; lambdas raise the nesting and count toward the enclosing function; no labelled jumps exist; cyclomatic = 1 + if/elif/loop/ternary/match section (not the `_` default)/and/or; parameters counted with default-valued and variadic ones",
	lang.CapFingerprints: "exact token text and structural kinds (identifiers/literals abstracted; node paths $Path and %Unique are literals), comments ignored",
	lang.CapDependencies: "file graph per Godot project (the directory of project.godot, else the repository root): res:// and relative paths in extends, preload() and load() (also ResourceLoader.load()) string literals, extends of a class_name, and uses of a class_name or of an autoload singleton (project.godot [autoload] entries marked *) of the same project; paths to non-script resources (.tscn, .tres, images) are not edges; test files excluded",
	lang.CapReferences:   "name-based identifier references; member access recorded as object.name; strings, node paths and string names are not references; no type inference",
}

func (a *Adapter) Limits() []string {
	return []string{
		"no type inference: references are matched by name, and a method called on a typed variable (enemy.hit()) is not linked to the class that declares it",
		"a script without class_name has no script-class symbol: parse results are per content, not per path, so it is not named after its file; its functions are methods without a container, named in reports with their file",
		"scenes (.tscn) and resources (.tres) are not read: a script attached to a scene node, a signal connected in the editor and a scene instanced by preload add no edge or reference (the unused-private-function rule reads scenes as text for method names)",
		"dynamic paths (load(path), load(\"res://\" + name)), uid:// paths and Godot 3 string connections (connect(\"pressed\", self, \"_on_pressed\")) are not followed",
		"a class_name or autoload edge is evidenced at line 1: the parse result records which names a file uses, not where",
		"Godot 4 syntax is the target; Godot 3 scripts are read as far as the grammar parses them (setget, export and onready keywords), with no special handling",
		"script-level code outside functions (variable initialisers, top-level lambdas) is not measured as a callable",
	}
}

// testPathRe classifies test/ and tests/ directories, the GUT and gdUnit4
// add-ons, and test_*.gd and *_test.gd files.
var testPathRe = regexp.MustCompile(`(^|/)(tests?|addons/gut|addons/gdUnit4)/|(^|/)test_[^/]*\.gd$|_test\.gd$`)

func (a *Adapter) IsTestPath(p string) bool { return testPathRe.MatchString(p) }

// PackageOf is the script file itself: a GDScript file is a class, and
// extends, preload() and load() name files.
func (a *Adapter) PackageOf(p string) string { return p }

var generatedRe = regexp.MustCompile(`(?i)auto-generated|@generated|generated by|do not edit`)

// ParseSyntax returns the Tree-sitter syntax tree (lang.SyntaxParser).
func (a *Adapter) ParseSyntax(src []byte) (*sitter.Tree, error) {
	return sitterutil.Parse(a.language, src)
}

// Parse parses GDScript source.
func (a *Adapter) Parse(src []byte) (*model.ParsedFile, error) {
	tree, err := sitterutil.Parse(a.language, src)
	if err != nil {
		return nil, err
	}
	defer tree.Close()
	root := tree.RootNode()
	pf := &model.ParsedFile{Refs: map[string]int{}, Lines: bytes.Count(src, []byte{'\n'}) + 1}
	pf.Generated = generatedRe.Match(src[:min(len(src), 600)])
	p := &fileParser{src: src, pf: pf, errs: sitterutil.Errors{Language: "gdscript"}}
	if root.HasError() {
		p.errs.Collect(root)
		pf.ParseErrors = p.errs.Diags
	}
	p.script(root)
	p.refs(root)
	sort.SliceStable(pf.Symbols, func(i, j int) bool { return pf.Symbols[i].StartLine < pf.Symbols[j].StartLine })
	return pf, nil
}

type fileParser struct {
	src  []byte
	pf   *model.ParsedFile
	errs sitterutil.Errors
}

var line, endLine = sitterutil.Line, sitterutil.EndLine

// text is a node's source text, "" for nil.
func text(n *sitter.Node, src []byte) string {
	if n == nil {
		return ""
	}
	return n.Utf8Text(src)
}

func (p *fileParser) text(n *sitter.Node) string { return text(n, p.src) }
