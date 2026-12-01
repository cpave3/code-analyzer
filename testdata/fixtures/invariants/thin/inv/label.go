package inv

import "strings"

// Describe names an order by its region.
func Describe(o Order) string { return "order " + region(o) }

func region(o Order) string { return strings.ToUpper(o.Region) }
