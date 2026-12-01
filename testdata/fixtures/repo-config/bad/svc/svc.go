// Package svc counts lines.
package svc

import (
	"log"
	"os"
	"strings"
)

// Count returns the number of non-empty lines.
func Count(text string) int {
	n := 0
	for _, l := range strings.Split(text, "\n") {
		if l == "-" {
			continue
			n--
		}
		if l != "" {
			n++
		}
	}
	return n
}

// Load counts the lines of a file.
func Load(path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		log.Printf("read %s: %v", path, err)
	}
	return Count(trim(string(data)))
}

func trim(s string) string { return strings.TrimSpace(s) }

func unusedHelper() int { return 1 }

// Rows lists the report rows.
func Rows() []string {
	var out []string
	out = append(out, "row 1")
	out = append(out, "row 2")
	out = append(out, "row 3")
	out = append(out, "row 4")
	out = append(out, "row 5")
	out = append(out, "row 6")
	out = append(out, "row 7")
	out = append(out, "row 8")
	out = append(out, "row 9")
	out = append(out, "row 10")
	out = append(out, "row 11")
	out = append(out, "row 12")
	out = append(out, "row 13")
	out = append(out, "row 14")
	out = append(out, "row 15")
	out = append(out, "row 16")
	out = append(out, "row 17")
	out = append(out, "row 18")
	out = append(out, "row 19")
	out = append(out, "row 20")
	out = append(out, "row 21")
	out = append(out, "row 22")
	out = append(out, "row 23")
	out = append(out, "row 24")
	out = append(out, "row 25")
	out = append(out, "row 26")
	out = append(out, "row 27")
	out = append(out, "row 28")
	out = append(out, "row 29")
	out = append(out, "row 30")
	out = append(out, "row 31")
	out = append(out, "row 32")
	out = append(out, "row 33")
	out = append(out, "row 34")
	out = append(out, "row 35")
	out = append(out, "row 36")
	out = append(out, "row 37")
	out = append(out, "row 38")
	out = append(out, "row 39")
	out = append(out, "row 40")
	out = append(out, "row 41")
	out = append(out, "row 42")
	out = append(out, "row 43")
	out = append(out, "row 44")
	out = append(out, "row 45")
	out = append(out, "row 46")
	out = append(out, "row 47")
	out = append(out, "row 48")
	out = append(out, "row 49")
	out = append(out, "row 50")
	out = append(out, "row 51")
	out = append(out, "row 52")
	out = append(out, "row 53")
	out = append(out, "row 54")
	out = append(out, "row 55")
	out = append(out, "row 56")
	out = append(out, "row 57")
	out = append(out, "row 58")
	out = append(out, "row 59")
	out = append(out, "row 60")
	out = append(out, "row 61")
	out = append(out, "row 62")
	out = append(out, "row 63")
	out = append(out, "row 64")
	out = append(out, "row 65")
	out = append(out, "row 66")
	out = append(out, "row 67")
	out = append(out, "row 68")
	out = append(out, "row 69")
	out = append(out, "row 70")
	out = append(out, "row 71")
	out = append(out, "row 72")
	out = append(out, "row 73")
	out = append(out, "row 74")
	out = append(out, "row 75")
	out = append(out, "row 76")
	out = append(out, "row 77")
	out = append(out, "row 78")
	out = append(out, "row 79")
	out = append(out, "row 80")
	out = append(out, "row 81")
	out = append(out, "row 82")
	out = append(out, "row 83")
	out = append(out, "row 84")
	out = append(out, "row 85")
	out = append(out, "row 86")
	out = append(out, "row 87")
	out = append(out, "row 88")
	out = append(out, "row 89")
	out = append(out, "row 90")
	return out
}
