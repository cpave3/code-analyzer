package changemap

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"strings"
)

//go:embed page.html
var page string

// dagre lays out the architecture and data diagrams (MIT; see
// vendor/LICENSE-dagre).
//
//go:embed vendor/dagre-1.1.4.min.js
var dagre string

// WriteHTML writes the map as one offline page: the data is embedded, and
// the page loads nothing.
func WriteHTML(w io.Writer, m *Map) error {
	js, err := json.Marshal(m)
	if err != nil {
		return err
	}
	// Keep "</script>" in names or paths from closing the data block.
	data := strings.ReplaceAll(string(js), "</", `<\/`)
	title := fmt.Sprintf("Map: %s %s", m.Repository, short(m.Target.Commit))
	if m.Base != nil {
		title = fmt.Sprintf("Map: %s %s..%s", m.Repository, short(m.Base.Commit), short(m.Target.Commit))
	}
	out := strings.Replace(page, "[[.Title]]", html.EscapeString(title), 1)
	out = strings.Replace(out, "[[.Data]]", data, 1)
	out = strings.Replace(out, "[[.Dagre]]", dagre, 1)
	_, err = io.WriteString(w, out)
	return err
}

func short(s string) string {
	if len(s) > 10 {
		return s[:10]
	}
	return s
}
