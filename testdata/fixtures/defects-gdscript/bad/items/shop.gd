class_name Shop
extends Node

const ItemScript = preload("res://items/item.gd")
const Menu = preload("res://ui/menu.gd")

var stock: Array[Item] = []


func api() -> String:
	return OS.get_environment("SHOP_API")


func total() -> int:
	var sum := 0
	for item in stock:
		sum += item.price
	return sum


func add(title: String, price: int) -> Error:
	if price < 0:
		return ERR_INVALID_PARAMETER
	var item: Item = ItemScript.new()
	item.title = title
	item.price = price
	stock.append(item)
	return OK


func label(item: Item) -> String:
	if item.price > 10:
		return "dear"
	return "cheap"


func open_menu() -> Menu:
	return Menu.new()
