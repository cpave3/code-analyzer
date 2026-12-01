package price

import "strings"

// noteAbroad moved here unchanged.
func noteAbroad(l Line) string {
	var b strings.Builder
	for i := 0; i < l.Units && i < 5; i++ {
		b.WriteString(l.SKU)
		b.WriteByte(',')
	}
	return b.String()
}
