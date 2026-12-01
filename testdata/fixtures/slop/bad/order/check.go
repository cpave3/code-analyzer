package order

// Largest is the line with the highest price, or nil for no lines.
func Largest(lines []Line) *Line {
	if len(lines) == 0 {
		return nil
	}
	best := &lines[0]
	price := best.Qty * best.Cents
	if best == nil {
		return nil
	}
	for i := range lines {
		if p := lines[i].Qty * lines[i].Cents; p > price {
			best, price = &lines[i], p
		}
	}
	return best
}
