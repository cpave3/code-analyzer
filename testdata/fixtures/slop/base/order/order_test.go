package order

import "testing"

func TestTotal(t *testing.T) {
	if got := Total([]Line{{Qty: 2, Cents: 150}, {Qty: 1, Cents: 99}}); got != 399 {
		t.Fatalf("Total = %d", got)
	}
}
