// Package layout is new. The report package's new code names its type only as
// a qualified type, which wires the type and what its method uses.
package layout

// Grid is a table's columns.
type Grid struct{ Cols int }

// Width is the grid's width in characters.
func (g Grid) Width() int { return cellWidth(g.Cols) }

func cellWidth(cols int) int { return cols * 8 }
