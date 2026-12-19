class_name Weapon
extends Resource

const Hud = preload("res://ui/hud.gd")

@export var power := 3
@export var title := "Sword"


func describe(prefix: String, items: Array) -> String:
	var parts := []
	for item in items:
		if item.power > power:
			parts.append(prefix + item.title.to_upper())
		elif item.power == power:
			parts.append(prefix + item.title)
	return ", ".join(parts)


func show_on(hud: Hud) -> void:
	hud.show_level()
