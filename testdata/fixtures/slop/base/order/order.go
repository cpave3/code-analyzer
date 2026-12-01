// Package order totals orders.
package order

// Line is an order line.
type Line struct {
	Qty   int
	Cents int
}

// Total is the sum of the lines' prices, in cents.
func Total(lines []Line) int {
	total := 0
	for _, l := range lines {
		total += l.Qty * l.Cents
	}
	return total
}
