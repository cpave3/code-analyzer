class_name Player
extends Actor

signal leveled_up(level: int)

enum Mode { WALK, RUN, DASH }

const MAX_LEVEL := 10
const WeaponScript = preload("res://items/weapon.gd")

var mode: Mode = Mode.WALK
var level := 1:
	get:
		return level
	set(value):
		if value > MAX_LEVEL:
			level = MAX_LEVEL
		else:
			level = value
		leveled_up.emit(level)


func damage_for(weapon: WeaponScript, critical: bool) -> int:
	var base := weapon.power * level
	if critical:
		base *= 2
		if mode == Mode.DASH:
			for i in level:
				if i % 2 == 0 and base < 100 or i > MAX_LEVEL:
					base += i
				elif i % 3 == 0:
					while base > 50:
						base -= 5
	elif mode == Mode.RUN:
		base += 1 if level > 3 else 0
	return base


func score(points: int) -> void:
	Events.scored.emit(points)


static func spawn(at: Vector2) -> Player:
	var p := Player.new()
	p.position = at
	return p


class Stats:
	var strength := 1

	func total() -> int:
		return strength * 2

	class Bonus:
		func apply(stats: Stats) -> int:
			return stats.total() + 1
