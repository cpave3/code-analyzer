package report

import "strings"

// JSONOptions and ToJSON are exported, but under internal/: only this module
// could use them, and only a test does.
type JSONOptions struct {
	Indent string
}

func (o JSONOptions) prefix() string { return o.Indent }

// ToJSON renders rows as a JSON array of names.
func ToJSON(rows []Row, o JSONOptions) string {
	var names []string
	for _, r := range rows {
		names = append(names, o.prefix()+`"`+r.Name+`"`)
	}
	return "[" + strings.Join(names, ",") + "]"
}
