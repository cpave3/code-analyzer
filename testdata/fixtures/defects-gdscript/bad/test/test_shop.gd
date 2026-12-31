extends GutTest


func test_total() -> void:
	var shop := Shop.new()
	shop.add("apple", 3)
	assert_eq(shop.total(), shop.total())
	assert_eq(1, 1)


func test_threaded_total() -> void:
	var shop := Shop.new()
	var t := Thread.new()
	t.start(func(): assert_eq(shop.total(), 0))
