extends Control

const HudScene = preload("res://scenes/hud.tscn")

var player: Player
var cap := 3


func _ready() -> void:
	Events.scored.connect(_on_scored)


func _on_scored(points: int) -> void:
	$Score.text = str(points)


func show_level() -> String:
	return "Level %d" % player.level


func _list_upgrades(lead: String, rows: Array) -> String:
	var out := []
	for row in rows:
		if row.power > cap:
			out.append(lead + row.title.to_upper())
		elif row.power == cap:
			out.append(lead + row.title)
	return ", ".join(out)


func upgrades(rows: Array) -> String:
	return _list_upgrades("+ ", rows)
