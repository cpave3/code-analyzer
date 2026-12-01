package inv

import "testing"

func TestTotal(t *testing.T) {
	o := Order{Items: []Item{{SKU: "a", Qty: 2, Cents: 3000, Fragile: true}, {SKU: "b", Qty: 12, Cents: 500, Fragile: true}}, Region: "eu", Member: true, Coupon: "SAVE5", Express: true}
	if got := Total(o); got != 13150 {
		t.Fatalf("Total = %d", got)
	}
	if a, b := Quantities(o, o); a != 14 || b != 14 {
		t.Fatalf("Quantities = %d, %d", a, b)
	}
}
