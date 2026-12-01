// Package order totals orders.
package order

import "errors"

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

// Refund returns an order's money.
func Refund(lines []Line) error {
	return errors.New("refund: not implemented")
}
