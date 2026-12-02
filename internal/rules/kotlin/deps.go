package kotlin

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	lkt "github.com/cameron/code-evaluator/internal/lang/kotlin"
	"github.com/cameron/code-evaluator/internal/rules"
)

// ---- dependencies ----

// topNames are a file's package and the names it declares at top level:
// classes, objects, interfaces, type aliases, functions and properties.
type topNames struct {
	pkg   string
	names []string
}

// fileTopNames reads a file's package and top-level names, cached by
// content.
func fileTopNames(f *rules.File) topNames {
	return f.Memo("kt:top", func() any {
		var out topNames
		for _, n := range rules.Named(f.Root()) {
			switch n.Kind() {
			case "package_header":
				out.pkg = f.Text(firstOf(n, "qualified_identifier", "identifier"))
			case "class_declaration", "object_declaration", "type_alias":
				out.names = append(out.names, lkt.TypeName(n, f.Source()))
			case "function_declaration":
				out.names = append(out.names, f.Text(n.ChildByFieldName("name")))
			case "property_declaration":
				out.names = append(out.names, propertyNames(f, n)...)
			case "annotated_expression", "infix_expression":
				if name := lkt.MisparsedAnnotationClass(n, f.Source()); name != "" {
					out.names = append(out.names, name)
				}
			}
		}
		return out
	}).(topNames)
}

// propertyNames are the names a property declaration declares.
func propertyNames(f *rules.File, n *sitter.Node) []string {
	var out []string
	rules.Walk(n, func(c *sitter.Node) bool {
		if c.Kind() == "variable_declaration" {
			out = append(out, f.Text(firstOf(c, "identifier")))
			return false
		}
		return c.Kind() == "property_declaration" || c.Kind() == "multi_variable_declaration"
	})
	return out
}

// generatedName matches classes Android generates at build time.
func generatedName(pkg, name string) bool {
	return name == "R" || name == "BuildConfig" || name == "Manifest" || strings.HasSuffix(name, "Binding") || strings.HasSuffix(pkg, ".databinding")
}

// importTarget splits a single-name import into the package it names and
// the top-level name in it: the segments before the first capitalised one
// (a class, or an object holding the imported member), else all but the
// last (a top-level function or property). ok is false for a wildcard or a
// one-segment import.
func importTarget(imp string) (pkg, name string, ok bool) {
	segs := strings.Split(imp, ".")
	if strings.HasSuffix(imp, ".*") || len(segs) < 2 {
		return "", "", false
	}
	at := len(segs) - 1
	for i, s := range segs {
		if s != "" && s[0] >= 'A' && s[0] <= 'Z' {
			at = i
			break
		}
	}
	if at == 0 {
		return "", "", false
	}
	return strings.Join(segs[:at], "."), segs[at], true
}

// unresolvedImport reports imports of a package the repository declares
// that name nothing the package declares at top level.
func unresolvedImport(c *rules.Context) {
	declared := map[string]map[string]bool{} // package -> top-level names
	for _, f := range c.Files {
		top := fileTopNames(f)
		if declared[top.pkg] == nil {
			declared[top.pkg] = map[string]bool{}
		}
		for _, n := range top.names {
			declared[top.pkg][n] = true
		}
	}
	java := javaSuffixes(c.AllPaths)
	unread := unreadPackages(c)
	for _, f := range c.Files {
		for _, imp := range f.Parsed.Imports {
			pkg, name, ok := importTarget(imp.Path)
			if !ok || declared[pkg] == nil || declared[pkg][name] || unread[pkg] || generatedName(pkg, name) || java[strings.ReplaceAll(pkg, ".", "/")+"/"+name+".java"] {
				continue
			}
			c.Report(rules.Finding{File: f.Path, Line: imp.Line, Key: "import:" + imp.Path,
				Message: "import " + imp.Path + ": package " + pkg + " is in the repository but declares no " + name + " (no Kotlin file of it declares it at top level, and no .java file at that path)"})
		}
	}
}

// unreadPackages are the packages of the snapshot's Kotlin files that the
// rules did not get (syntax errors, vendored or excluded): a name one of
// them declares is not seen, so imports of those packages are not judged.
func unreadPackages(c *rules.Context) map[string]bool {
	checked := map[string]bool{}
	for _, f := range c.Files {
		checked[f.Path] = true
	}
	out := map[string]bool{}
	ad := lkt.New()
	for _, p := range c.AllPaths {
		if !strings.HasSuffix(p, ".kt") || checked[p] {
			continue
		}
		if src, err := c.ReadFile(p); err == nil {
			if pf, err := ad.Parse(src); err == nil {
				out[pf.PackageName] = true
			}
		}
	}
	return out
}

// javaSuffixes are every trailing run of path segments of the snapshot's
// .java files: a/b/C.java is there when some …/a/b/C.java could declare
// the class a.b.C.
func javaSuffixes(paths []string) map[string]bool {
	out := map[string]bool{}
	for _, p := range paths {
		if !strings.HasSuffix(p, ".java") {
			continue
		}
		segs := strings.Split(p, "/")
		for i := range segs {
			out[strings.Join(segs[i:], "/")] = true
		}
	}
	return out
}
