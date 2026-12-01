// Package report renders rows of a table.
package report

import (
	"strconv"
	"strings"

	"example.com/island/internal/layout"
)

// Row is one line of a report.
type Row struct {
	Name  string
	Count int
}

// Render renders rows as text, one per line. Its new call of footer wires
// footer and count in, and newStyle wires style and its method.
func Render(rows []Row) string {
	var b strings.Builder
	b.WriteString(header())
	s := newStyle()
	for _, r := range rows {
		b.WriteString(s.apply(r.Name) + "\n")
	}
	b.WriteString(footer(rows))
	return b.String()
}

func header() string { return "name\n" }

func footer(rows []Row) string {
	return "rows " + count(rows) + " width " + strconv.Itoa(gridFor(rows).Width()) + "\n"
}

func gridFor(rows []Row) layout.Grid { return layout.Grid{Cols: len(rows)} }

func count(rows []Row) string { return strconv.Itoa(len(rows)) }

type style struct{ upper bool }

func newStyle() style { return style{upper: false} }

func (s style) apply(name string) string {
	if s.upper {
		return strings.ToUpper(name)
	}
	return name
}

// String is a new method of an existing type: methods may satisfy an
// interface, so what they use is wired.
func (r Row) String() string { return cell(r.Name) }

func cell(s string) string { return "[" + s + "]" }

// orphan is new and used by nothing: the dead-code rules report it, not this.
func orphan() string { return "unused" }

// format and formatCell refer to each other only, but an older variable is
// also named format, so by name they look used: a same-named identifier
// hides an island.
func format(rows []Row) string { return formatCell(rows[0]) }

func formatCell(r Row) string { return r.Name }
