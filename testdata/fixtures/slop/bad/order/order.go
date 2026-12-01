// Package order totals orders.
package order

// Line is an order line.
type Line struct {
	Qty   int
	Cents int
}

// Total is the sum of the lines' prices, in cents.
func Total(lines []Line) int {
	// Now uses a running total instead of the old slice of subtotals.
	total := 0
	for _, l := range lines {
		// add the line total
		total += l.Qty * l.Cents
	}
	// return the total
	return total
}
