package gdscript

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/lang"
	"github.com/cameron/code-evaluator/internal/model"
)

// graphOf parses files and builds the graph, classifying with IsTestPath.
func graphOf(t *testing.T, files map[string]string) (*lang.Graph, []model.Diagnostic) {
	t.Helper()
	a := New()
	in := lang.GraphInput{ReadFile: func(p string) ([]byte, error) {
		if s, ok := files[p]; ok {
			return []byte(s), nil
		}
		return nil, errors.New("not found")
	}}
	for p, src := range files {
		in.AllPaths = append(in.AllPaths, p)
		if !strings.HasSuffix(p, ".gd") {
			continue
		}
		class := model.ClassSource
		if a.IsTestPath(p) {
			class = model.ClassTest
		}
		in.Files = append(in.Files, lang.GraphFile{Path: p, Class: class, Parsed: parse(t, src)})
	}
	sort.Strings(in.AllPaths)
	sort.Slice(in.Files, func(i, j int) bool { return in.Files[i].Path < in.Files[j].Path })
	return a.BuildGraph(in)
}

// edges lists "from -> to:line" sorted.
func edges(g *lang.Graph) string {
	var out []string
	for from, tos := range g.Edges {
		for to, locs := range tos {
			out = append(out, fmt.Sprintf("%s -> %s:%d", from, to, locs[0].Line))
		}
	}
	sort.Strings(out)
	return strings.Join(out, "\n")
}

func TestGraph(t *testing.T) {
	g, diags := graphOf(t, map[string]string{
		"game/project.godot":      "config_version=5\n\n[autoload]\n\nEvents=\"*res://autoload/events.gd\"\nHidden=\"res://autoload/hidden.gd\"\nMusic=\"*res://autoload/music.tscn\"\n\n[display]\nwindow/size=1\n",
		"game/autoload/events.gd": "extends Node\nsignal scored\n",
		"game/autoload/hidden.gd": "extends Node\n",
		"game/actors/actor.gd":    "class_name Actor\nextends CharacterBody2D\n",
		"game/actors/player.gd": `extends Actor

const Weapon = preload("res://items/weapon.gd")
const Sprite = preload("res://art/player.png")
var helper = load("helper.gd")
var missing = load("res://items/missing.gd")

func _ready():
	Events.scored.connect(_on_scored)
	Hidden.ping()
	var shop: Shop = null
`,
		"game/actors/helper.gd":    "extends RefCounted\n",
		"game/items/weapon.gd":     "extends Resource\n",
		"game/ui/shop.gd":          "class_name Shop\nextends Control\nvar w = preload(\"res://items/weapon.gd\")\n",
		"game/test/test_player.gd": "extends GutTest\nfunc test_it():\n\tvar p = Actor.new()\n\tvar w = preload(\"res://items/weapon.gd\")\n",
		"other/project.godot":      "config_version=5\n",
		"other/shop_user.gd":       "extends Node\nvar s: Shop\n",
	})
	want := strings.Join([]string{
		"game/actors/player.gd -> game/actors/actor.gd:1",
		"game/actors/player.gd -> game/actors/helper.gd:5",
		"game/actors/player.gd -> game/autoload/events.gd:1",
		"game/actors/player.gd -> game/items/weapon.gd:3",
		"game/actors/player.gd -> game/ui/shop.gd:1",
		"game/ui/shop.gd -> game/items/weapon.gd:3",
	}, "\n")
	if got := edges(g); got != want {
		t.Errorf("edges\n%s\nwant\n%s", got, want)
	}
	if g.Nodes["game/test/test_player.gd"] || !g.Nodes["other/shop_user.gd"] {
		t.Errorf("nodes: %v", g.Nodes)
	}
	var codes []string
	for _, d := range diags {
		codes = append(codes, d.Code+" "+d.File+":"+fmt.Sprint(d.Line)+" "+d.Message)
	}
	if strings.Join(codes, "\n") != "import_unresolved game/actors/player.gd:6 res://items/missing.gd is not a script of the project" {
		t.Errorf("diagnostics: %v", codes)
	}
}

// Without project.godot the repository root is res://.
func TestGraphWithoutProject(t *testing.T) {
	g, _ := graphOf(t, map[string]string{
		"addons/kit/a.gd": "extends \"res://addons/kit/b.gd\"\n",
		"addons/kit/b.gd": "class_name KitBase\n",
		"c.gd":            "var k: KitBase\n",
	})
	want := "addons/kit/a.gd -> addons/kit/b.gd:1\nc.gd -> addons/kit/b.gd:1"
	if got := edges(g); got != want {
		t.Errorf("edges\n%s\nwant\n%s", got, want)
	}
}
