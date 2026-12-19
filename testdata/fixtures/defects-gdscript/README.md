GDScript defect rules on a Godot 4 project, read, not run (`_nocompile.txt`).
- base: clean code the rules must not flag (engine callbacks, a method a scene connects, an error code
  that is handled, a typed local returned at once, an asserting thread that is joined).
- bad: one instance of every rule implemented for GDScript: `items/slop.gd` (unused preload and local,
  unreachable statement, a private function nothing names, an error code dropped, identical branches, a
  redundant boolean, an immediate return, a mixed and nested condition, a nested ternary, a stub, an empty
  inner class, `@warning_ignore`, restating, narrating and commented-out comments, an undeclared
  `SHOP_REGION`, a preload of a missing script); `items/shop.gd` preloads `ui/menu.gd`, which
  `codeeval.json` forbids; `test/test_shop.gd` (a tautological `assert_eq`, an assertion on an unjoined
  thread); `project.godot` sets a warning to ignore.
- clean: the same features without the defects.
