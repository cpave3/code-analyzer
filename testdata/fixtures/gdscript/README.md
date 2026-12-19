A Godot 4 project (`project.godot` with an `Events` autoload), read, not run (`_nocompile.txt`).
- base: `Player` (class_name) extends `Actor` by class name and preloads `items/weapon.gd`; it has inner
  classes (`Player.Stats`, `Player.Stats.Bonus`), a property with get/set bodies, a signal, an enum and
  constants, and uses the `Events` autoload. `ui/hud.gd` uses `Player` by class name and preloads a scene
  (not an edge). `test/test_player.gd` is a GUT test.
- cycle: `items/weapon.gd` uses `Player` → a file cycle player ↔ weapon.
- nest-bad: `Player.damage_for` gains nested conditionals → an existing function becomes a hotspot.
- reuse-bad: `ui/hud.gd` re-implements `Weapon.describe` as a private copy → structural clone.
- parse-error: `ui/hud.gd` gets a syntax error: it is reported, and the run does not fail.
- layering: `items/weapon.gd` preloads `ui/hud.gd`, which `codeeval.json` forbids (items must not depend on ui).
