class_name Actor
extends CharacterBody2D

var health := 100


func take_damage(amount: int) -> void:
	health = max(health - amount, 0)
	if health == 0:
		Events.died.emit()
