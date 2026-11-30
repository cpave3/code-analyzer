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
	total := discounted(o, o.Units*unit)
	fee := shipping(o)
	if total < 0 {
		return fee
	}
	return total + fee
}

func discounted(o Order, total int) int {
	if o.Tier == "gold" {
		total -= total / 10
	} else if o.Tier == "silver" {
		total -= total / 20
	}
	if strings.HasPrefix(o.Code, "SAVE") && o.Units > 1 {
		total -= 5
	}
	return total
}

// shipping is an order's shipping fee.
func shipping(o Order) int {
	fee := 5
	if o.Region == "au" || o.Region == "nz" {
		fee = 8
	} else if o.Region == "eu" {
		fee = 12
	}
	if o.Express && o.Units > 3 {
		fee *= 3
	} else if o.Express {
		fee *= 2
	}
	if o.Gift {
		fee += 2
	}
	return fee
}

// Label is an order's label.
func Label(o Order) string {
	parts := []string{}
	for _, p := range []string{o.Region, o.Tier, o.Code} {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, strings.ToLower(p))
		}
	}
	return strings.Join(parts, "/")
}

// Slip is an order's packing slip.
func Slip(o Order) string {
	parts := []string{}
	for _, p := range []string{o.Region, o.Tier, o.Code} {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, strings.ToLower(p))
		}
	}
	return "slip " + strings.Join(parts, " ")
}
