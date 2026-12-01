// Package report renders rows of a table.
package report

import (
	"strconv"
	"strings"
)

// Row is one line of a report.
type Row struct {
	Name  string
	Count int
}

// Render renders rows as text, one per line.
func Render(rows []Row) string {
	var b strings.Builder
	b.WriteString(header())
	for _, r := range rows {
		b.WriteString(r.Name + "\n")
	}
	return b.String()
}

func header() string { return "name\n" }

// summary and totalLine are new code in an existing file: that file is not
// new, but nothing in it that existed before calls them.
func summary(rows []Row) string { return "total " + totalLine(rows) }

func totalLine(rows []Row) string {
	n := 0
	for _, r := range rows {
		n += r.Count
	}
	return strconv.Itoa(n)
}
