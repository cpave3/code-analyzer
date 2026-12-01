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

// Total is an order's price with discount and shipping, in cents.
func Total(o Order) int {
	subtotal, weight, fragile, bulky := 0, 0, 0, 0
	for _, it := range o.Items {
		if it.Qty <= 0 {
			continue
		}
		subtotal += it.Qty * it.Cents
		weight += it.Qty
		if it.Fragile {
			fragile++
			if it.Qty > 10 {
				bulky++
			}
		}
	}
	return finish(subtotal, weight, fragile, bulky, o.Member, o.Coupon, o.Region, o.Express)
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

// finish applies the discount and shipping.
func finish(subtotal, weight, fragile, bulky int, member bool, coupon, region string, express bool) int {
	discount := 0
	if member {
		if subtotal > 10000 {
			discount = subtotal / 10
		} else if subtotal > 5000 {
			discount = subtotal / 20
		}
	}
	if coupon == "SAVE5" && subtotal > 500 {
		discount += 500
	}
	shipping := 0
	switch region {
	case "au", "nz":
		shipping = 800
	case "eu":
		shipping = 1200
	default:
		shipping = 1500
	}
	if express {
		if weight > 20 {
			shipping *= 3
		} else {
			shipping *= 2
		}
	}
	if fragile > 0 {
		shipping += fragile * 100
		if bulky > 0 {
			shipping += bulky * 250
		}
	}
	total := subtotal - discount + shipping
	if total < 0 {
		return 0
	}
	return total
}
