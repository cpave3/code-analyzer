package gdscript

import (
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/config"
	lgd "github.com/cameron/code-evaluator/internal/lang/gdscript"
	"github.com/cameron/code-evaluator/internal/rules/catalog"
	"github.com/cameron/code-evaluator/internal/rules/rulestest"
)

func check(t *testing.T, rule string, files map[string]string, want ...string) {
	t.Helper()
	got := rulestest.Summary(rulestest.Run(t, lgd.New(), Register, rule, files))
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s got\n%s\nwant\n%s", rule, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestRedundantBoolean(t *testing.T) {
	check(t, catalog.RedundantBoolean, map[string]string{"a.gd": `class_name A

func ready(x):
	if x > 1:
		return true
	else:
		return false

func guard(x):
	if x:
		return false
	return true

func chain(x):
	if x == 1:
		return true
	elif x == 2:
		return false
	else:
		return false
`},
		"advisory a.gd:4 `if x > 1` returns true, otherwise false: return the condition itself (`return x > 1`)",
		"advisory a.gd:10 `if x` returns false and the next statement returns true: return the condition itself (`return !x`)",
	)
}

func TestIdenticalBranches(t *testing.T) {
	check(t, catalog.IdenticalBranches, map[string]string{"a.gd": `class_name A

func pick(x):
	if x == 1:
		print(x)
		return 1
	elif x == 2:
		print(x)
		return 1
	else:
		return 2

func all_same(x):
	match x:
		1:
			return 0
		2:
			return 0
		_:
			return 0

func strings_differ(x):
	if x:
		label = &"idle"
	else:
		label = &"walk"
	if x:
		path = $Left
	else:
		path = $Right

func bound(x):
	match x:
		var a when a > 1:
			print(a)
			return a
		var b:
			print(b)
			return b
`},
		"advisory a.gd:7 this branch of the if/else chain does the same as the one at line 4 (2 statements): merge their conditions, or move the shared code out",
		"advisory a.gd:14 every branch of this switch does the same thing: the conditions make no difference, so keep the code once without them",
	)
}

func TestImmediateReturn(t *testing.T) {
	check(t, catalog.ImmediateReturn, map[string]string{"a.gd": `func total(xs):
	var sum = xs.reduce(func(a, b): return a + b)
	return sum

func typed(xs):
	var n: int = xs.size()
	return n
`},
		"advisory a.gd:2 `sum` is returned right after it is assigned: return `xs.reduce(func(a, b): return a + b)` directly, unless the name says something the expression does not",
	)
}

func TestMixedCondition(t *testing.T) {
	check(t, catalog.MixedCondition, map[string]string{"a.gd": `func ok(a, b, c, d, e):
	if a or (b and not (c and (d or e))):
		pass
	if (a and b) or (c and not (d or e)):
		pass
	if a and b and c:
		pass
`},
		"advisory a.gd:2 condition alternates `||` and `&&` 3 levels deep, with 2 nested group(s) and 5 operands; the groups to name: `not (c and (d or e))`. Give each group a name that says what it means (a local boolean, or a small predicate named for the rule it checks) and combine the names, so the condition reads as one level",
	)
}

func TestNestedTernary(t *testing.T) {
	check(t, catalog.NestedTernary, map[string]string{"a.gd": `func f(a, b, c):
	var x = (1 if b else 2) if a else 3
	var y = 1 if a else 2 if b else 3
	var z = 1 if a else 2 if b else 3 if c else 4
	return 1 if a else 2
`},
		"advisory a.gd:2 a ternary with 1 more nested in its value, condition or else branch, 2 deep: which `else` belongs to which `if` has to be worked out. Write it as if/elif with early returns or a match, or name the inner choice (a local, or a small function named for what it decides)",
		"advisory a.gd:4 a chain of 3 ternaries (x if a else y if b else z). When its cases are values of one thing, make it a match or a Dictionary lookup; otherwise write it as if/elif with early returns, so each case reads on its own line",
	)
}

func TestComments(t *testing.T) {
	check(t, catalog.ChangeNarration, map[string]string{"a.gd": `class_name A

# Previously this used a timer.
func run():
	pass # for now
`},
		"advisory a.gd:3 comment narrates the change that wrote it (\"previously\"): \"Previously this used a timer.\". Say what the code does and why, or delete the comment",
		"advisory a.gd:5 comment defers the work (\"for now\"): \"for now\". Say what the code does and why, or delete the comment",
	)
	check(t, catalog.RestatesCode, map[string]string{"a.gd": `func run(hp):
	# increment the counter
	counter += 1
`},
		"advisory a.gd:2 comment \"increment the counter\" restates the statement below it (`counter += 1`): say why, or delete it",
	)
}

func TestUnusedImport(t *testing.T) {
	check(t, catalog.UnusedImport, map[string]string{
		"a.gd": `class_name A
const Weapon = preload("res://weapon.gd")
const Unused = preload("res://unused.gd")
const Shared = preload("res://shared.gd")
var Later = load("res://later.tres")
const MAX = 3

func f():
	return Weapon.new()
`,
		"b.gd": "func g():\n\treturn A.Shared\n",
	},
		"gate a.gd:3 `const Unused = preload(\"res://unused.gd\")` loads a resource under a name nothing uses: no script of the repository names Unused",
		"gate a.gd:5 `var Later = load(\"res://later.tres\")` loads a resource under a name nothing uses: no script of the repository names Later",
	)
}

func TestUnusedVariable(t *testing.T) {
	check(t, catalog.UnusedVariable, map[string]string{"a.gd": `var field = 1

func f(xs):
	var unused = 1
	var used = 2
	var _ignored = 3
	var captured = 4
	var cb = func(): return captured
	cb.call()
	return used

var prop = 0:
	set(v):
		var tmp = v
		prop = v
`},
		"gate a.gd:4 local variable unused is declared and never used",
		"gate a.gd:14 local variable tmp is declared and never used",
	)
}

func TestUnreachable(t *testing.T) {
	check(t, catalog.UnreachableCode, map[string]string{"a.gd": `func f(xs):
	for x in xs:
		if x:
			continue
			print(x)
	return 1
	# a comment is not code
	print("never")
`},
		"gate a.gd:8 unreachable: `print(\"never\")` follows `return 1`",
		"gate a.gd:5 unreachable: `print(x)` follows `continue`",
	)
}

func TestUnusedPrivate(t *testing.T) {
	check(t, catalog.UnusedPrivateFunction, map[string]string{
		"game/player.gd": `extends Node

func _ready():
	_used()

func _used():
	pass

func _dead():
	pass

func _on_button_pressed():
	pass

func _called_by_string():
	pass

@rpc func _remote():
	pass

func public_unused():
	pass

func _process(delta):
	call("_called_by_string")
`,
		"game/player.tscn": "[connection signal=\"pressed\" from=\"Button\" to=\".\" method=\"_on_button_pressed\"]\n",
		"test/test_x.gd":   "func _helper():\n\tpass\n",
	},
		"gate game/player.gd:9 private function _dead is never used: its name appears nowhere else in the repository's scripts, scenes or resources",
	)
}

func TestUnresolvedImport(t *testing.T) {
	check(t, catalog.UnresolvedImport, map[string]string{
		"game/project.godot": "config_version=5\n",
		"game/a.gd": `extends "res://base.gd"
const B = preload("res://missing.gd")
const Icon = preload("res://art/icon.png")
const Gone = preload("res://art/gone.png")
var rel = load("helpers/x.gd")
var uid = load("uid://abc123")
`,
		"game/base.gd":      "extends Node\n",
		"game/art/icon.png": "",
		"other.gd":          "extends Node2D\nconst X = preload(\"res://nope.gd\")\n",
	},
		"gate game/a.gd:2 preload names res://missing.gd, which is not in the repository (res:// is game/)",
		"gate game/a.gd:4 preload names res://art/gone.png, which is not in the repository (res:// is game/)",
		"gate game/a.gd:5 load names helpers/x.gd, which is not in the repository (res:// is game/)",
		"gate other.gd:2 preload names res://nope.gd, which is not in the repository (res:// is the repository root)",
	)
}

func TestEmptyHandler(t *testing.T) {
	check(t, catalog.EmptyHandler, map[string]string{"a.gd": `func save(f):
	var err = f.store()
	if err != OK:
		pass
	if OK != f.close():
		# closing twice is harmless
		pass
	if err != OK:
		pass
	else:
		print("ok")
`},
		"gate a.gd:3 `if err != OK` only passes: the error code is checked and dropped. Handle it, return it, or report it (push_error)",
	)
}

func TestTautological(t *testing.T) {
	check(t, catalog.TautologicalAssertion, map[string]string{
		"test/test_player.gd": `extends GutTest

func test_it():
	var p = Player.new()
	assert_eq(p.hp, p.hp)
	assert_eq(1, 1)
	assert_true(true)
	assert_eq(p.hp, 10)
	assert_eq(p.roll(), p.roll())
	assert_that(p.name).is_equal(p.name)
	assert(true)
`,
		"src/player.gd": "func f():\n\tassert(true)\n",
	},
		"gate test/test_player.gd:5 `assert_eq(p.hp, p.hp)` cannot fail: it compares p.hp with itself",
		"gate test/test_player.gd:6 `assert_eq(1, 1)` cannot fail: it compares two literals",
		"gate test/test_player.gd:7 `assert_true(true)` cannot fail: it asserts the literal true",
		"gate test/test_player.gd:10 `is_equal(p.name)` cannot fail: it compares p.name with itself",
		"gate test/test_player.gd:11 `assert(true)` cannot fail: it asserts the literal true",
	)
}

func TestLostAsync(t *testing.T) {
	check(t, catalog.LostAsyncAssertion, map[string]string{"test/test_thread.gd": `extends GutTest

func test_lost():
	var t = Thread.new()
	t.start(func(): assert_eq(compute(), 3))

func test_joined():
	var t = Thread.new()
	t.start(func(): assert_eq(compute(), 3))
	t.wait_to_finish()
`},
		"gate test/test_thread.gd:5 the lambda passed to start() asserts on another thread and nothing calls wait_to_finish(): the test can end before it runs, and a failure there is not reported",
	)
}

func TestSuppressionDirective(t *testing.T) {
	check(t, catalog.SuppressionDirective, map[string]string{"a.gd": `extends Node

@warning_ignore("unused_parameter") # the engine passes delta
func _process(delta):
	pass

func f():
	@warning_ignore("integer_division")
	var x = 5 / 2
	# gdlint: ignore=max-line-length
	return x

@warning_ignore_start("unused_signal")
signal a
@warning_ignore_restore("unused_signal")
`},
		"advisory a.gd:3 `@warning_ignore` turns off GDScript warnings unused_parameter for a block (reason: \"the engine passes delta\")",
		"advisory a.gd:8 `@warning_ignore` turns off GDScript warnings integer_division for one line, with no reason given",
		"advisory a.gd:10 `# gdlint: ignore` turns off gdlint checks max-line-length for one line, with no reason given",
		"advisory a.gd:13 `@warning_ignore_start` turns off GDScript warnings unused_signal for a block, with no reason given",
	)
}

func TestRelaxedConfig(t *testing.T) {
	check(t, catalog.RelaxedAnalysisConfig, map[string]string{
		"project.godot":       "[debug]\n\ngdscript/warnings/unused_variable=0\ngdscript/warnings/untyped_declaration=0\ngdscript/warnings/untyped_declaration=2\ngdscript/warnings/native_method_override=1\ngdscript/warnings/exclude_addons=false\n",
		"tools/project.godot": "[debug]\ngdscript/warnings/enable=false\n",
		".gdlintrc":           "disable:\n- function-name\n- max-line-length\nmax-line-length: 120\n",
		"a.gd":                "extends Node\n",
	},
		"advisory .gdlintrc:2 gdlintrc disables the gdlint check function-name",
		"advisory .gdlintrc:3 gdlintrc disables the gdlint check max-line-length",
		"advisory project.godot:3 project.godot sets the GDScript warning unused_variable to ignore, below its default warn",
		"advisory project.godot:6 project.godot sets the GDScript warning native_method_override to warn, below its default error",
		"advisory tools/project.godot:2 project.godot turns every GDScript warning off (gdscript/warnings/enable=false)",
	)
}

func TestUndeclaredKey(t *testing.T) {
	cfg := map[string]string{
		".env.example":     "API_URL=\n",
		"net.gd":           "func url():\n\tif OS.has_environment(\"API_URL\"):\n\t\treturn OS.get_environment(\"API_URL\")\n\treturn OS.get_environment(\"API_TOKEN\")\n",
		"test/test_net.gd": "func test_x():\n\tOS.get_environment(\"TEST_ONLY\")\n",
	}
	got := rulestest.Summary(rulestest.Check(t, lgd.New(), Register, catalog.UndeclaredKey, cfg, keysConfig()).Findings())
	want := "advisory net.gd:4 reads the configuration key API_TOKEN, which .env.example does not declare"
	if strings.Join(got, "\n") != want {
		t.Errorf("got %v", got)
	}
}

func TestStubBody(t *testing.T) {
	check(t, catalog.StubBody, map[string]string{"a.gd": `func todo():
	# TODO: load the save file
	pass

func noop():
	pass

func unfinished():
	push_error("not implemented")

func _ready():
	push_error("could not open the save")
`},
		"advisory a.gd:1 `todo` is a stub: its whole body is only a TODO comment. Implement it, or remove it and its callers",
		"advisory a.gd:8 `unfinished` is a stub: its whole body is `push_error(\"not implemented\")`. Implement it, or remove it and its callers",
	)
}

func TestEmptyClass(t *testing.T) {
	check(t, catalog.EmptyClass, map[string]string{"a.gd": `class_name A

class Empty:
	pass

class Marker extends RefCounted:
	pass

class Full:
	var x = 1
`},
		"advisory a.gd:3 class `Empty` is empty: give it its members, or remove it",
	)
}

func TestCommentedOut(t *testing.T) {
	check(t, catalog.CommentedOutCode, map[string]string{"a.gd": `func f(hp):
	# health -= hp
	# if health <= 0:
	# 	die()
	## A doc comment: var x = 1
	# The player loses health when hit.
	return hp
`},
		"advisory a.gd:2 3 lines of commented-out code (`health -= hp`): delete it, version control keeps the old version; if it shows an example, say so in prose around it",
	)
}

func keysConfig() *config.Config {
	cfg := config.Default()
	cfg.ConfigKeys.Declarations = []string{".env.example"}
	return cfg
}
