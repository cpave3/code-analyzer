class_name Slop
extends Node

const Unused = preload("res://items/item.gd")
const Missing = preload("res://items/missing.gd")


func region() -> String:
	return OS.get_environment("SHOP_REGION")


func discount(item: Item) -> int:
	var unused := 5
	return item.price / 2
	print("never")


func _dead() -> void:
	pass


func save(file: FileAccess) -> void:
	var err := file.get_error()
	if err != OK:
		pass
	print(Missing)


func describe(item: Item) -> String:
	if item.price > 10:
		print(item.title)
		return "dear"
	elif item.price > 5:
		print(item.title)
		return "dear"
	return "cheap"


func is_dear(item: Item) -> bool:
	if item.price > 10:
		return true
	else:
		return false


func doubled(item: Item) -> int:
	var twice = item.price * 2
	return twice


func eligible(a: bool, b: bool, c: bool, d: bool, e: bool) -> bool:
	return a or (b and not (c and (d or e)))


func tier(item: Item) -> String:
	return ("gold" if item.price > 100 else "silver") if item.price > 10 else "bronze"


func refund(item: Item) -> void:
	# TODO: refund the item
	pass


class Empty:
	pass


@warning_ignore("integer_division")
func halve(n: int) -> int:
	return n / 2


func restock(counter: int) -> int:
	# increment the counter
	counter += 1
	return counter


func sell(item: Item) -> void:
	# for now we only print the sale
	print(item.title)


func audit(item: Item) -> void:
	# item.price -= 1
	# print(item.price)
	print(item)
