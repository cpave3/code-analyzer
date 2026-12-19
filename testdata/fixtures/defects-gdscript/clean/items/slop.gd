class_name Slop
extends Node

const ItemScript = preload("res://items/item.gd")


func api() -> String:
	return OS.get_environment("SHOP_API")


func discount(item: Item) -> int:
	return item.price / 2


func save(file: FileAccess) -> Error:
	var err := file.get_error()
	if err != OK:
		push_error("could not save: %s" % error_string(err))
	return err


func is_dear(item: Item) -> bool:
	return item.price > 10


func doubled(item: Item) -> int:
	return item.price * 2


func tier(item: Item) -> String:
	if item.price > 100:
		return "gold"
	if item.price > 10:
		return "silver"
	return "bronze"


func make() -> Item:
	return ItemScript.new()
