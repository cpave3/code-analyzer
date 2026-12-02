package judgement

import (
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/lang/kotlin"
)

// K10: a supertype is a delegation specifier's own type, not a type
// argument of a superclass constructor call.
func TestKotlinSupertypes(t *testing.T) {
	src := []byte(`package p

interface Marker

class Consumer : Base(make<Marker>()), Comparable<Consumer>, Marker by Impl()
`)
	tree, err := kotlin.New().ParseSyntax(src)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	var got []string
	root := tree.RootNode()
	for i := uint(0); i < root.NamedChildCount(); i++ {
		if c := root.NamedChild(i); c.Kind() == "class_declaration" && kotlin.TypeName(c, src) == "Consumer" {
			got = ktSupertypes(c, src)
		}
	}
	if strings.Join(got, ",") != "Base,Comparable,Marker" {
		t.Errorf("supertypes: %v", got)
	}
	f := &file{g: ktGrammar, src: src, tree: tree}
	if subs := ktSubtypes(f, "Marker"); strings.Join(subs, ",") != "Consumer" {
		t.Errorf("Marker subtypes: %v", subs)
	}
	src2 := []byte("package p\n\ninterface Marker\n\nclass Consumer : Base(make<Marker>())\n")
	tree2, _ := kotlin.New().ParseSyntax(src2)
	defer tree2.Close()
	if subs := ktSubtypes(&file{g: ktGrammar, src: src2, tree: tree2}, "Marker"); len(subs) != 0 {
		t.Errorf("a constructor argument's type argument is not a supertype: %v", subs)
	}
}
