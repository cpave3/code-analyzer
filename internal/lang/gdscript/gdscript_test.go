package gdscript

import (
	"fmt"
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/model"
)

const symbolSample = `class_name Player
extends "res://actors/actor.gd"

signal died(reason: String)
signal hit

enum State { IDLE, RUN }
const MAX_HP := 10
const Weapon = preload("res://weapons/weapon.gd")
var speed := 1.0

var health: int = 10:
	get:
		return health
	set(value):
		health = clamp(value, 0, MAX_HP)

var plain_setget = 3: set = _set_hp

func _ready() -> void:
	var double = func(x): return x * 2
	print(double.call(speed))

static func make(a, b: int, c := 3, d: float = 2.0, ...rest) -> Player:
	return Player.new()

func _init(x):
	super(x)

func _set_hp(v):
	pass

class Inner extends Node:
	func foo():
		return 1
	class Deeper:
		func bar():
			pass
`

// describe lists symbols as "kind container.name start-end signature".
func describe(pf *model.ParsedFile) string {
	var out []string
	for _, s := range pf.Symbols {
		vis := ""
		if !s.Exported {
			vis = " private"
		}
		out = append(out, fmt.Sprintf("%s %s %d-%d %s%s", s.Kind, s.DisplayName(), s.StartLine, s.EndLine, s.Signature, vis))
	}
	return strings.Join(out, "\n")
}

func parse(t *testing.T, src string) *model.ParsedFile {
	t.Helper()
	pf, err := New().Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return pf
}

func TestSymbols(t *testing.T) {
	pf := parse(t, symbolSample)
	want := strings.Join([]string{
		"type Player 1-38 class_name",
		"type Player.died 4-4 signal",
		"type Player.hit 5-5 signal",
		"type Player.State 7-7 enum",
		"type Player.MAX_HP 8-8 const",
		"type Player.Weapon 9-9 const",
		"method Player.health 12-16 property",
		"method Player._ready 20-22 () -> void private",
		"method Player.make 24-25 (a, b: int, c := 3, d: float = 2.0, ...rest) -> Player",
		"method Player._init 27-28 (x) private",
		"method Player._set_hp 30-31 (v) private",
		"type Player.Inner 33-38 class",
		"method Player.Inner.foo 34-35 ()",
		"type Player.Inner.Deeper 36-38 class",
		"method Player.Inner.Deeper.bar 37-38 ()",
	}, "\n")
	if got := describe(pf); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if pf.PackageName != "Player" {
		t.Errorf("package name %q: the class_name", pf.PackageName)
	}
	if len(pf.ParseErrors) != 0 {
		t.Errorf("parse errors: %+v", pf.ParseErrors)
	}
}

// A script without class_name has no script-class symbol (Parse sees
// content, not the file name): its functions are methods without a
// container, and its inner classes are named from the file.
func TestSymbolsWithoutClassName(t *testing.T) {
	pf := parse(t, "extends Node\n\nfunc run():\n\tpass\n\nclass Item:\n\tfunc cost():\n\t\treturn 1\n")
	want := "method run 3-4 ()\ntype Item 6-8 class\nmethod Item.cost 7-8 ()"
	if got := describe(pf); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if pf.PackageName != "" {
		t.Errorf("package name %q", pf.PackageName)
	}
}

const refSample = `class_name Shop
extends "res://base/store.gd"

const Item = preload("res://items/item.gd")
const Icon = preload("res://art/icon.png")
var scene = load("res://scenes/shop.tscn")
var dyn = load(path_of("x"))
var rel = preload("helpers/math.gd")

@export var stock: Array[Item] = []

# Inventory is not a use in a comment
func sell(item: Item, count := 1) -> void:
	for slot in stock:
		if slot == item:
			Inventory.remove(item, count)
	emit_signal("sold")
	var cb = func(x): return x + count
	match count:
		var n:
			print(n)
	var r = ResourceLoader.load("res://data/prices.gd")
	self.total += Pricing.price_of(item)
`

func TestRefsAndImports(t *testing.T) {
	pf := parse(t, refSample)
	var imps []string
	for _, imp := range pf.Imports {
		imps = append(imps, fmt.Sprintf("%d %s %s", imp.Line, imp.Name, imp.Path))
	}
	wantImps := "2 extends res://base/store.gd\n4 preload res://items/item.gd\n5 preload res://art/icon.png\n6 load res://scenes/shop.tscn\n8 preload helpers/math.gd\n22 load res://data/prices.gd"
	if got := strings.Join(imps, "\n"); got != wantImps {
		t.Errorf("imports\n%s\nwant\n%s", got, wantImps)
	}
	for name, want := range map[string]int{
		"Item": 2, "stock": 1, "item": 3, "count": 3, "Inventory": 1, "Inventory.remove": 1, "remove": 1,
		"Pricing": 1, "Pricing.price_of": 1, "price_of": 1, "total": 1, "path_of": 1, "n": 1, "slot": 1, "Array": 1,
		"emit_signal": 1, "ResourceLoader": 1, "load": 3, "preload": 3,
	} {
		if pf.Refs[name] != want {
			t.Errorf("refs[%s] = %d, want %d", name, pf.Refs[name], want)
		}
	}
	for _, not := range []string{"export", "self", "cb", "sell", "Shop", "Icon", "res", "sold"} {
		if pf.Refs[not] != 0 {
			t.Errorf("%s is not a use: %d", not, pf.Refs[not])
		}
	}
}

func TestIsTestPath(t *testing.T) {
	a := New()
	for p, want := range map[string]bool{
		"test/test_player.gd": true, "tests/unit/inventory.gd": true, "game/test/x.gd": true,
		"addons/gut/gut.gd": true, "addons/gdUnit4/src/core.gd": true,
		"scripts/test_player.gd": true, "scripts/player_test.gd": true,
		"scripts/player.gd": false, "scripts/testing.gd": false, "scripts/contest.gd": false,
		"addons/dialogue/dialogue.gd": false, "latest/x.gd": false,
	} {
		if got := a.IsTestPath(p); got != want {
			t.Errorf("IsTestPath(%s) = %v, want %v", p, got, want)
		}
	}
}

// A syntax error is reported, not returned, and the rest of the file is
// still read; a symbol spanning the error is marked.
func TestParseErrors(t *testing.T) {
	pf := parse(t, "func ok():\n\treturn 1\n\nfunc broken(:\n\tpass\n\nfunc after():\n\tif true\n\t\tpass\n")
	if len(pf.ParseErrors) == 0 || pf.ParseErrors[0].Code != "parse_error" || pf.ParseErrors[0].Language != "gdscript" {
		t.Fatalf("parse errors: %+v", pf.ParseErrors)
	}
	if len(pf.Symbols) == 0 || pf.Symbols[0].Name != "ok" || pf.Symbols[0].InErrorRegion {
		t.Errorf("symbols: %s", describe(pf))
	}
}

// Renamed copies share a structural fingerprint; changed code does not;
// comments are ignored.
func TestFingerprints(t *testing.T) {
	pf := parse(t, `func a(items):
	var total = 0
	for it in items:
		total += it.price * 2
	return total

func b(rows):
	# sum the rows
	var sum = 0
	for r in rows:
		sum += r.cost * 3
	return sum

func c(rows):
	var sum = 0
	for r in rows:
		if r:
			sum += r.cost
	return sum
`)
	fa, fb, fc := pf.Symbols[0], pf.Symbols[1], pf.Symbols[2]
	if fa.StructFP != fb.StructFP || fa.ExactFP == fb.ExactFP {
		t.Errorf("renamed copy: struct %v exact %v", fa.StructFP == fb.StructFP, fa.ExactFP == fb.ExactFP)
	}
	if fa.StructFP == fc.StructFP || len(fa.MinHash) == 0 || fa.Tokens < 20 {
		t.Errorf("different code: %+v", fc)
	}
}
