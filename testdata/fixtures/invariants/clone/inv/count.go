package inv

// unitCount counts the units of an order.
func unitCount(o Order) int {
	units := 0
	for _, it := range o.Items {
		if it.Qty > 0 && it.SKU != "" {
			units += it.Qty
		}
	}
	return units
}

// Units are the units of an order.
func Units(o Order) int { return unitCount(o) }
