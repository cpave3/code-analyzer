extends Control

var shop: Shop


func _ready() -> void:
	$Buy.pressed.connect(_on_buy_pressed)


func _on_buy_pressed() -> void:
	var err := shop.add("apple", 2)
	if err != OK:
		push_error("could not add the apple: %s" % error_string(err))
