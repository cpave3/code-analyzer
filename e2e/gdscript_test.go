package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// `codeeval languages` lists GDScript as supported, with every capability
// and its limits.
func TestGDScriptLanguages(t *testing.T) {
	out := cli(t, "languages").stdout
	block := regexp.MustCompile(`(?m)^  gdscript .*\n(?:    .*\n)*`).FindString(out)
	if block == "" {
		t.Fatalf("gdscript not listed:\n%s", out)
	}
	for _, want := range []string{"extensions [.gd]", "+ symbols", "+ complexity", "+ fingerprints", "+ dependencies", "+ references", "! no type inference", "! scenes (.tscn)"} {
		if !strings.Contains(block, want) {
			t.Errorf("languages: no %q in\n%s", want, block)
		}
	}
	if strings.Contains(block, "not supported") {
		t.Errorf("a capability is missing:\n%s", block)
	}
}

// The snapshot of the fixture Godot project: callables and cognitive
// complexity per script, and the file graph from extends, preload, a
// class_name and the autoload (the test file and the scene preload add no
// edge).
func TestGDScriptScore(t *testing.T) {
	r := cli(t, "score", "--repo", repos["gdscript"], "--rev", "base", "--format", "json", "--no-cache")
	var rep struct {
		Coverage struct {
			SupportedSourceFiles, ParseErrorFiles int
		}
		Modules []struct {
			ID         string
			Components struct{ Callables, CognitiveTotal, InternalEdges int }
		}
	}
	if err := json.Unmarshal([]byte(r.stdout), &rep); err != nil {
		t.Fatalf("decode: %v\n%s", err, r.stderr)
	}
	var got []string
	for _, m := range rep.Modules {
		got = append(got, fmt.Sprintf("%s callables=%d cognitive=%d edges=%d", m.ID, m.Components.Callables, m.Components.CognitiveTotal, m.Components.InternalEdges))
	}
	want := []string{
		"actors/actor.gd callables=1 cognitive=1 edges=1",
		"actors/player.gd callables=6 cognitive=3 edges=3",
		"autoload/events.gd callables=0 cognitive=0 edges=0",
		"items/weapon.gd callables=1 cognitive=4 edges=0",
		"ui/hud.gd callables=3 cognitive=0 edges=2",
	}
	if !slices.Equal(got, want) {
		t.Errorf("modules\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if rep.Coverage.SupportedSourceFiles != 5 || rep.Coverage.ParseErrorFiles != 0 {
		t.Errorf("coverage: %+v", rep.Coverage)
	}

	dir := t.TempDir()
	jsonOut := filepath.Join(dir, "graph.json")
	cli(t, "graph", "--repo", repos["gdscript"], "--rev", "base", "--output", filepath.Join(dir, "graph.html"), "--json", jsonOut, "--no-cache")
	data, err := os.ReadFile(jsonOut)
	if err != nil {
		t.Fatal(err)
	}
	var g struct {
		Imports []struct {
			From, To string
			Sites    []string
		}
		Callables []struct{ Name string }
	}
	if err := json.Unmarshal(data, &g); err != nil {
		t.Fatal(err)
	}
	var edges []string
	for _, imp := range g.Imports {
		edges = append(edges, strings.TrimPrefix(imp.From, "gdscript:")+" -> "+strings.TrimPrefix(imp.To, "gdscript:")+" "+strings.Join(imp.Sites, ","))
	}
	wantEdges := []string{
		"actors/actor.gd -> autoload/events.gd actors/actor.gd:1",   // the Events autoload
		"actors/player.gd -> actors/actor.gd actors/player.gd:2",    // extends Actor
		"actors/player.gd -> autoload/events.gd actors/player.gd:1", // Events
		"actors/player.gd -> items/weapon.gd actors/player.gd:9",    // preload
		"ui/hud.gd -> actors/player.gd ui/hud.gd:1",                 // var player: Player
		"ui/hud.gd -> autoload/events.gd ui/hud.gd:1",               // Events
	}
	if !slices.Equal(edges, wantEdges) {
		t.Errorf("edges\n%s\nwant\n%s", strings.Join(edges, "\n"), strings.Join(wantEdges, "\n"))
	}
}

// Change mode on GDScript: a class_name use back is a file cycle, nesting
// an existing function makes it a hotspot, a re-implemented method is a
// structural clone, the configured layering rule is a violation at the
// preload, and a syntax error is named without failing the run.
func TestGDScriptChange(t *testing.T) {
	cyc, _ := checked(t, "gdscript", "base", "cycle")
	var got []string
	for _, f := range cyc.Factors {
		got = append(got, f.Change+" "+f.Kind+" "+f.Language+" "+f.Module)
	}
	if strings.Join(got, ", ") != "introduced cycle gdscript actors/player.gd, introduced cycle gdscript items/weapon.gd" {
		t.Errorf("cycle: %v", got)
	}

	nest, _ := checked(t, "gdscript", "base", "nest-bad")
	at := lineOf(t, filepath.Join(fixtures, "gdscript/nest-bad/actors/player.gd"), "func damage_for")
	if len(nest.Factors) != 1 || factorAt(nest.Factors[0]) != "introduced complexity actors/player.gd:"+itoa(at)+" Player.damage_for" {
		t.Errorf("nest: %+v", nest.Factors)
	}

	clone, _ := checked(t, "gdscript", "base", "reuse-bad")
	copyAt := lineOf(t, filepath.Join(fixtures, "gdscript/reuse-bad/ui/hud.gd"), "func _list_upgrades")
	if len(clone.Factors) != 1 || clone.Factors[0].Kind != "duplication" ||
		!slices.Equal(relatedSymbols(clone.Factors[0]), []string{"items/weapon.gd:8 Weapon.describe", "ui/hud.gd:" + itoa(copyAt) + " _list_upgrades"}) {
		t.Errorf("clone: %+v", clone.Factors)
	}

	layer, _ := checked(t, "gdscript", "base", "layering", "--config", scenarios["gdscript"].Config)
	imp := lineOf(t, filepath.Join(fixtures, "gdscript/layering/items/weapon.gd"), `preload("res://ui/hud.gd")`)
	var kinds []string
	for _, f := range layer.Factors {
		kinds = append(kinds, factorAt(f))
	}
	if !slices.Contains(kinds, "introduced rule_violation items/weapon.gd:"+itoa(imp)+" ") {
		t.Errorf("layering: %v", kinds)
	}

	broken, r := checked(t, "gdscript", "base", "parse-error")
	if r.code != 0 || strings.Join(broken.Size.SyntaxErrorFiles, ",") != "ui/hud.gd" {
		t.Errorf("parse error: exit %d, %+v", r.code, broken.Size)
	}
}
