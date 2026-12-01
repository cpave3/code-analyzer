// Package report renders rows of a table.
package report

import "strings"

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
