package gdscript

import (
	"path"
	"regexp"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	lgd "github.com/cameron/code-evaluator/internal/lang/gdscript"
	"github.com/cameron/code-evaluator/internal/rules"
)

// usedElsewhere reports a name another GDScript file of the repository
// references.
func usedElsewhere(c *rules.Context, self *rules.File, name string) bool {
	for _, f := range c.Files {
		if f != self && f.Parsed != nil && f.Parsed.Refs[name] > 0 {
			return true
		}
	}
	return false
}

// ---- unused imports: preloaded constants ----

// loaded is the call a member declaration's value is, when it preloads or
// loads a literal path: `const X = preload("res://x.gd")`.
func loaded(f *rules.File, n *sitter.Node) *sitter.Node {
	v := n.ChildByFieldName("value")
	if v == nil || v.Kind() != "call" || !topLevel(n) {
		return nil
	}
	if fn := f.Text(lgd.Callee(v)); fn != "preload" && fn != "load" {
		return nil
	}
	if args := rules.Named(v.ChildByFieldName("arguments")); len(args) == 1 && args[0].Kind() == "string" {
		return v
	}
	return nil
}

func unusedImport(c *rules.Context) {
	c.EachNode(false, []string{"const_statement", "variable_statement"}, func(f *rules.File, n *sitter.Node) {
		call := loaded(f, n)
		name := f.Text(n.ChildByFieldName("name"))
		if call == nil || f.Parsed.Refs[name] > 0 || usedElsewhere(c, f, name) {
			return
		}
		c.AtNode(f, n, symbol, "preload:"+name, "`"+rules.Norm(f.Text(n))+"` loads a resource under a name nothing uses: no script of the repository names "+name, "")
	})
}

// ---- unused local variables ----

// callables are the nodes whose bodies hold locals.
var callables = []string{"function_definition", "constructor_definition", "lambda", "get_body", "set_body"}

func unusedVariable(c *rules.Context) {
	c.EachNode(false, []string{"variable_statement"}, func(f *rules.File, n *sitter.Node) {
		name := f.Text(n.ChildByFieldName("name"))
		scope := rules.Ancestor(n, callables...)
		if scope == nil || topLevel(n) || strings.HasPrefix(name, "_") {
			return
		}
		if rules.CountIdents(f, scope, identifiers)[name] == 0 {
			c.AtNode(f, n, symbol, "var:"+name, "local variable "+name+" is declared and never used", "")
		}
	})
}

var identifiers = map[string]bool{"identifier": true}

// ---- unreachable code ----

// jumps leave their body.
var jumps = map[string]bool{"return_statement": true, "break_statement": true, "continue_statement": true}

func unreachable(c *rules.Context) {
	c.EachNode(false, []string{"body"}, func(f *rules.File, n *sitter.Node) {
		stmts := rules.Code(n)
		for i, s := range stmts[:max(len(stmts)-1, 0)] {
			if jumps[s.Kind()] {
				next := stmts[i+1]
				c.AtNode(f, next, symbol, "after:"+rules.Norm(f.Text(s))+"|"+rules.Norm(f.Text(next)),
					"unreachable: `"+rules.Norm(f.Text(next))+"` follows `"+rules.Norm(f.Text(s))+"`", "")
				return
			}
		}
	})
}

// ---- unused private functions ----

// virtuals are engine callbacks: methods the engine calls by name, which a
// script overrides (Object, Node, CanvasItem, Control, physics bodies,
// MainLoop, Resource, EditorPlugin, EditorScript and the import plugins).
var virtuals = regexp.MustCompile(`^_(?:init|static_init|ready|process|physics_process|enter_tree|exit_tree|input|unhandled_input|unhandled_key_input|shortcut_input|notification|draw|gui_input|get|set|get_property_list|property_can_revert|property_get_revert|validate_property|to_string|integrate_forces|get_configuration_warnings|can_drop_data|drop_data|get_drag_data|make_custom_tooltip|has_point|structured_text_parser|get_minimum_size|get_tooltip|initialize|iteration|physics_frame|finalize|process_frame|setup_local_to_scene|reset_state|get_rid|run|enable_plugin|disable_plugin|enter|exit|handles|edit|make_visible|clear|save_external_data|apply_changes|build|get_plugin_name|get_plugin_icon|has_main_screen|get_state|set_state|get_window_layout|set_window_layout|get_unsaved_status|get_breakpoints|forward_\w+|get_\w+_name|get_import_\w+|get_option_visibility|get_preset_\w+|get_priority|get_recognized_extensions|get_resource_type|get_save_extension|get_visible_name|import|can_handle|generate|parse_\w+|post_import|pre_import|execute|iter_init|iter_next|iter_get|mouse_enter|mouse_exit|mouse_shape_enter|mouse_shape_exit|input_event|area_\w+|body_\w+)$`)

// textResources are the files that name methods as text: scenes and
// resources connect signals to methods by name.
var textResources = map[string]bool{".tscn": true, ".tres": true, ".godot": true, ".cfg": true}

// mentions are the words of every GDScript file and text resource that
// can name a method: identifiers, strings (call("_x"), Callable(self,
// "_x")), comments, and scene signal connections (method="_on_x").
func mentions(c *rules.Context) map[string]int {
	return c.Memo("gd:mentions", func() any {
		out := map[string]int{}
		add := func(src []byte) {
			for _, w := range word.FindAll(src, -1) {
				out[string(w)]++
			}
		}
		for _, f := range c.Files {
			add(f.Source())
		}
		for _, p := range c.AllPaths {
			if !textResources[path.Ext(p)] || c.ReadFile == nil {
				continue
			}
			if data, err := c.ReadFile(p); err == nil {
				add(data)
			}
		}
		return out
	}).(map[string]int)
}

var word = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)

// private reports a function a script keeps to itself: named with a
// leading _, not an engine callback, without annotations (@rpc functions
// are called by name over the network), outside tests.
func private(f *rules.File, n *sitter.Node) bool {
	name := f.Text(n.ChildByFieldName("name"))
	return strings.HasPrefix(name, "_") && !virtuals.MatchString(name) && !rules.HasChild(n, "annotations") && !f.Test() && topLevel(n)
}

func unusedPrivate(c *rules.Context) {
	c.EachNode(true, []string{"function_definition"}, func(f *rules.File, n *sitter.Node) {
		if !private(f, n) {
			return
		}
		name := f.Text(n.ChildByFieldName("name"))
		if mentions(c)[name] <= 1 {
			c.AtNode(f, n, symbol, "private:"+name, "private function "+name+" is never used: its name appears nowhere else in the repository's scripts, scenes or resources", "")
		}
	})
}
