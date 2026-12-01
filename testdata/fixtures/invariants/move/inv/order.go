// Package inv prices orders. Total is a hotspot (cognitive complexity 23,
// debt 8 at the default threshold); itemsTotal and linesTotal are
// structural copies.
package inv

// Item is an order line.
type Item struct {
	SKU     string
	Qty     int
	Cents   int
	Fragile bool
}

// Order is an order to price.
type Order struct {
	Items   []Item
	Region  string
	Member  bool
	Coupon  string
	Express bool
}

// Quantities are the item and line counts of two orders.
func Quantities(a, b Order) (int, int) { return itemsTotal(a), linesTotal(b) }

func itemsTotal(o Order) int {
	n := 0
	for _, it := range o.Items {
		if it.Qty > 0 && it.SKU != "" {
			n += it.Qty
		}
	}
	return n
}

func linesTotal(o Order) int {
	lines := 0
	for _, line := range o.Items {
		if line.Qty > 0 && line.SKU != "" {
			lines += line.Qty
		}
	}
	return lines
}
