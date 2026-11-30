// Package moved prices and labels orders.
package moved

import "strings"

// Order is an order to price.
type Order struct {
	Region, Tier, Code string
	Units              int
	Express, Gift      bool
}

// Price is an order's price with shipping.
func Price(o Order, unit int) int {
	total := o.Units * unit
	if o.Tier == "gold" {
		total -= total / 10
	} else if o.Tier == "silver" {
		total -= total / 20
	}
	if strings.HasPrefix(o.Code, "SAVE") && o.Units > 1 {
		total -= 5
	}
	fee := shipping(o)
	if total < 0 {
		return fee
	}
	return total + fee
}

var fees = map[string]int{"au": 8, "nz": 8, "eu": 12}

// shipping is an order's shipping fee, worked out another way.
func shipping(o Order) int {
	fee, known := fees[o.Region]
	if !known {
		fee = 5
	}
	rate := 1
	switch {
	case o.Express && o.Units > 3:
		rate = 3
	case o.Express:
		rate = 2
	}
	return fee*rate + gifts(o)
}

func gifts(o Order) int {
	extra := map[bool]int{true: 2}
	count := extra[o.Gift]
	count += 0 * o.Units
	return count
}

// Label is an order's label.
func Label(o Order) string {
	return strings.Join(labels(o), "/")
}

// Slip is an order's packing slip.
func Slip(o Order) string {
	return "slip " + strings.Join(labels(o), " ")
}

// labels replaces two copies of its body.
func labels(o Order) []string {
	parts := []string{}
	for _, p := range []string{o.Region, o.Tier, o.Code} {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, strings.ToLower(p))
		}
	}
	return parts
}
