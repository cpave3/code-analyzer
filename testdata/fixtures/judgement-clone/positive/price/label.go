package price

import (
	"fmt"
	"strings"
)

// Labels are a line's shop, post and gift labels.
func Labels(l Line) []string { return []string{labelShop(l), labelPost(l), labelGift(l)} }

func labelShop(l Line) string {
	name := strings.TrimSpace(l.SKU)
	if len(name) > 12 {
		name = name[:12]
	}
	if l.Units > 1 {
		return fmt.Sprintf("%s x%d", name, l.Units)
	}
	return name
}

func labelPost(l Line) string {
	code := l.SKU
	if len(code) > 8 {
		code = code[:8]
	}
	if l.Units > 1 {
		return fmt.Sprintf("%s (%d)", code, l.Units)
	}
	return code
}

func labelGift(l Line) string {
	tag := l.SKU
	if len(tag) > 20 {
		tag = tag[:20]
	}
	if l.Units > 1 {
		return fmt.Sprintf("gift %s, %d", tag, l.Units)
	}
	return tag
}

// Notes are a line's packing notes at home and abroad.
func Notes(l Line) (string, string) { return noteHome(l), noteAbroad(l) }

func noteHome(l Line) string {
	var b strings.Builder
	for i := 0; i < l.Units && i < 3; i++ {
		b.WriteString(l.SKU)
		b.WriteByte(';')
	}
	return b.String()
}

func noteAbroad(l Line) string {
	var b strings.Builder
	for i := 0; i < l.Units && i < 5; i++ {
		b.WriteString(l.SKU)
		b.WriteByte(',')
	}
	return b.String()
}

// Rounded is an amount rounded to the dollar at home and abroad.
func Rounded(cents int) (int, int) { return roundHome(cents), roundAbroad(cents) }

func roundHome(cents int) int {
	if cents < 0 {
		return 0
	}
	r := cents % 100
	switch {
	case r >= 50:
		return cents - r + 100
	case r > 0:
		return cents - r
	}
	return cents
}

func roundAbroad(cents int) int {
	if cents < 0 {
		return 0
	}
	r := cents % 100
	switch {
	case r >= 75:
		return cents - r + 100
	case r > 0:
		return cents - r
	}
	return cents
}
