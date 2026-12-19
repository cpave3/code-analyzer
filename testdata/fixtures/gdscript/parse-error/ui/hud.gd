extends Control

const HudScene = preload("res://scenes/hud.tscn")

var player: Player


func _ready() -> void:
	Events.scored.connect(_on_scored)


func _on_scored(points: int) -> void:
	$Score.text = str(points)


func show_level() -> String:
	return "Level %d" % (player.level
