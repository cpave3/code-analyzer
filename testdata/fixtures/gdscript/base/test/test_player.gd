extends GutTest


func test_damage_doubles_on_critical() -> void:
	var p := Player.spawn(Vector2.ZERO)
	var w := Weapon.new()
	assert_eq(p.damage_for(w, true), 6)
