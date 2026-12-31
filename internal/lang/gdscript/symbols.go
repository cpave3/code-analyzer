package gdscript

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/lang/fingerprint"
	"github.com/cameron/code-evaluator/internal/lang/sitterutil"
	"github.com/cameron/code-evaluator/internal/model"
)

// named are a node's named children, comments left out.
var named = sitterutil.Named

// ClassName is the name a script's class_name statement declares, "" when
// it has none.
func ClassName(root *sitter.Node, src []byte) string {
	for _, c := range named(root) {
		if c.Kind() == "class_name_statement" {
			return text(c.ChildByFieldName("name"), src)
		}
	}
	return ""
}

// script records the script class (when class_name names it) and its
// members.
func (p *fileParser) script(root *sitter.Node) {
	name := ClassName(root, p.src)
	p.pf.PackageName = name
	if name != "" {
		p.typeSymbol(root, name, "class_name")
	}
	p.members(root, name)
}

// members records the declarations of a script or class body; container
// is the enclosing class ("" for a script without class_name).
func (p *fileParser) members(body *sitter.Node, container string) {
	for _, m := range named(body) {
		switch m.Kind() {
		case "signal_statement", "enum_definition", "const_statement":
			if nm := m.ChildByFieldName("name"); nm != nil {
				p.typeSymbol(m, qualify(container, p.text(nm)), declKind[m.Kind()])
			}
		case "class_definition":
			p.class(m, container)
		case "function_definition", "constructor_definition":
			p.callable(m, m.ChildByFieldName("body"), CallableName(m, p.src), container)
		case "variable_statement", "export_variable_statement", "onready_variable_statement":
			if Accessors(m) {
				p.callable(m, m.ChildByFieldName("setget"), p.text(m.ChildByFieldName("name")), container)
			}
		}
	}
}

var declKind = map[string]string{"signal_statement": "signal", "enum_definition": "enum", "const_statement": "const"}

// qualify names a member of container.
func qualify(container, name string) string {
	if container == "" {
		return name
	}
	return container + "." + name
}

// CallableName is a function's name, or _init for a constructor.
func CallableName(n *sitter.Node, src []byte) string {
	if n.Kind() == "constructor_definition" {
		return "_init"
	}
	return text(n.ChildByFieldName("name"), src)
}

// Accessors reports a property with a get or set body (not one naming
// accessor functions, set = _set_x, which are callables of their own).
func Accessors(n *sitter.Node) bool {
	sg := n.ChildByFieldName("setget")
	if sg == nil {
		return false
	}
	for _, c := range named(sg) {
		if c.Kind() == "get_body" || c.Kind() == "set_body" {
			return true
		}
	}
	return false
}

func (p *fileParser) class(n *sitter.Node, container string) {
	nm := n.ChildByFieldName("name")
	if nm == nil {
		return
	}
	name := qualify(container, p.text(nm))
	p.typeSymbol(n, name, "class")
	if body := n.ChildByFieldName("body"); body != nil {
		p.members(body, name)
	}
}

// typeSymbol records a non-callable symbol declared by n (a script's root
// for its class_name, spanning its code); a class's fingerprint is its
// member names.
func (p *fileParser) typeSymbol(n *sitter.Node, name, kind string) {
	start, end, body := line(n), endLine(n), n.ChildByFieldName("body")
	if kids := named(n); n.Kind() == "source" && len(kids) > 0 {
		start, end, body = line(kids[0]), endLine(kids[len(kids)-1]), n
	}
	var fb fingerprint.Builder
	for _, m := range named(body) {
		if nm := m.ChildByFieldName("name"); nm != nil {
			fb.Add(p.text(nm), "ID")
		}
	}
	p.pf.Symbols = append(p.pf.Symbols, model.Symbol{Name: name, Kind: model.KindType, Exported: exported(name), StartLine: start, EndLine: end,
		ExactFP: fb.Exact(), StructFP: fb.Struct(), Tokens: fb.Tokens(), Signature: kind, InErrorRegion: p.errs.In(start, end)})
}

// exported: GDScript has no visibility modifiers; by convention a name
// starting with _ is private (engine callbacks such as _ready included).
func exported(name string) bool {
	return !strings.HasPrefix(name[strings.LastIndex(name, ".")+1:], "_")
}

// callable records a callable: decl spans its lines, body is measured.
func (p *fileParser) callable(decl, body *sitter.Node, name, container string) {
	if body == nil || name == "" {
		return
	}
	// every callable is a method of its script's class, named or not, so a
	// copy in a script without class_name is a clone of the original
	sym := model.Symbol{Name: name, Container: container, Kind: model.KindMethod, Exported: exported(name), StartLine: line(decl), EndLine: endLine(decl)}
	params := decl.ChildByFieldName("parameters")
	sym.Signature = signature(decl, params, p.src)
	var fb fingerprint.Builder
	if params != nil {
		p.tokens(params, &fb)
	}
	p.tokens(body, &fb)
	sym.ExactFP, sym.StructFP, sym.Tokens, sym.MinHash = fb.Exact(), fb.Struct(), fb.Tokens(), fb.MinHash()
	sym.Metrics = measure(body, p.src, name, ParamCount(params))
	sym.Metrics.Lines = sym.EndLine - sym.StartLine + 1
	sym.InErrorRegion = p.errs.In(sym.StartLine, sym.EndLine)
	p.pf.Symbols = append(p.pf.Symbols, sym)
}

// signature is a function's parameter list and return type as written;
// "property" for a property's accessors.
func signature(decl, params *sitter.Node, src []byte) string {
	if params == nil {
		return "property"
	}
	sig := norm(text(params, src))
	if ret := decl.ChildByFieldName("return_type"); ret != nil {
		sig += " -> " + norm(text(ret, src))
	}
	return sig
}

func norm(s string) string { return strings.Join(strings.Fields(s), " ") }

// paramKinds are the parameter forms of a parameter list.
var paramKinds = sitterutil.Kinds("identifier", "typed_parameter", "default_parameter", "typed_default_parameter", "variadic_parameter")

// ParamCount is the number of parameters; default-valued and variadic ones
// are counted.
func ParamCount(list *sitter.Node) int {
	n := 0
	for _, c := range named(list) {
		if paramKinds[c.Kind()] {
			n++
		}
	}
	return n
}

// literalKinds are abstracted to LIT in structural fingerprints; a node
// path ($Path, %Unique) is one.
var literalKinds = sitterutil.Kinds("string", "integer", "float", "true", "false", "null", "string_name", "node_path", "get_node")

func (p *fileParser) tokens(n *sitter.Node, fb *fingerprint.Builder) {
	switch k := n.Kind(); {
	case sitterutil.IsComment(k):
	case literalKinds[k]:
		fb.Add(p.text(n), "LIT")
	case n.ChildCount() == 0 && (k == "identifier" || k == "name"):
		fb.Add(p.text(n), "ID")
	case n.ChildCount() == 0:
		fb.Add(p.text(n), k)
	default:
		for i := uint(0); i < n.ChildCount(); i++ {
			p.tokens(n.Child(i), fb)
		}
	}
}
