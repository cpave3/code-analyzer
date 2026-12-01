// Package price totals and labels order lines for each sales channel. Each
// pair below is a structural copy, as duplication debt counts them.
package price

import "strings"

// Line is an order line.
type Line struct {
	SKU   string
	Units int
	Cents int
	Gift  bool
}

// Retail is a retail order's total.
func Retail(lines []Line) int { return retailTotal(lines) }

// Wholesale is a wholesale order's total.
func Wholesale(lines []Line) int { return wholesaleTotal(lines) }

func retailTotal(lines []Line) int {
	total := 0
	for _, l := range lines {
		if l.Units <= 0 {
			continue
		}
		total += l.Units * l.Cents
		if l.Gift {
			total += 150
		}
		if l.Units > 100 {
			total -= l.Cents // bulk lines get one unit free
		}
	}
	return total
}

func wholesaleTotal(lines []Line) int {
	sum := 0
	for _, x := range lines {
		if x.Units <= 0 {
			continue
		}
		sum += x.Units * x.Cents
		if x.Gift {
			sum += 90
		}
	}
	return sum
}

// Stock counts units per SKU coming in and going out.
func Stock(in, out []Line) (map[string]int, map[string]int) { return stockIn(in), stockOut(out) }

func stockIn(lines []Line) map[string]int {
	counts := map[string]int{}
	for _, l := range lines {
		if l.SKU == "" {
			return nil
		}
		counts[strings.ToUpper(l.SKU)] += l.Units
	}
	return counts
}

func stockOut(lines []Line) map[string]int {
	counts := map[string]int{}
	for _, l := range lines {
		if l.SKU == "" {
			return nil
		}
		counts[strings.ToLower(l.SKU)] += l.Units
	}
	return counts
}

// Packing is how a line ships, at home and abroad.
func Packing(l Line) (string, string) { return packHome(l), packAbroad(l) }

func packHome(l Line) string {
	switch {
	case l.Units > 10:
		return "pallet:" + l.SKU
	case l.Units > 1:
		return "box:" + l.SKU
	case l.Gift:
		return "wrap:" + l.SKU
	default:
		return "bag:" + l.SKU
	}
}

func packAbroad(l Line) string {
	switch {
	case l.Units > 20:
		return "crate:" + l.SKU
	case l.Units > 2:
		return "carton:" + l.SKU
	case l.Gift:
		return "wrap:" + l.SKU
	default:
		return "parcel:" + l.SKU
	}
}

// Tax is the tax on an amount at home and abroad.
func Tax(cents int, gift bool) (int, int) { return taxHome(cents, gift), taxAbroad(cents, gift) }

func taxHome(cents int, gift bool) int {
	if gift || cents <= 0 {
		return 0
	}
	if cents > 10000 {
		return cents / 10
	}
	if cents > 1000 {
		return cents / 20
	}
	if cents > 100 {
		return cents / 40
	}
	return cents / 50
}

func taxAbroad(cents int, gift bool) int {
	if gift || cents <= 0 {
		return 0
	}
	if cents > 20000 {
		return cents / 8
	}
	if cents > 2000 {
		return cents / 16
	}
	if cents > 200 {
		return cents / 32
	}
	return cents / 64
}

// Weights is the weight of the gift and plain lines, at home and abroad.
func Weights(lines []Line) (int, int, int, int) {
	g, p := weighHome(lines)
	h, q := weighAbroad(lines)
	return g, p, h, q
}

func weighHome(lines []Line) (gifts int, plain int) {
	for i := range lines {
		w := lines[i].Units * 3
		if lines[i].Gift {
			gifts += w + 1
		} else {
			plain += w
		}
	}
	return gifts, plain
}

func weighAbroad(lines []Line) (gifts int, plain int) {
	for i := range lines {
		w := lines[i].Units * 5
		if lines[i].Gift {
			gifts += w + 2
		} else {
			plain += w
		}
	}
	return gifts, plain
}
