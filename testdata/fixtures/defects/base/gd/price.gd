class_name Price
extends RefCounted

var amount := 0


func with_tax(rate: float) -> float:
	return amount * (1.0 + rate)
