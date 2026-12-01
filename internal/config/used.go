package config

import (
	"fmt"
	"strings"
)

// Used says, in a report, which configuration was used: the files laid over
// the built-in defaults, bottom first, and in a change a note when the
// change edits the repository's file. A report made with the defaults alone
// leaves it out.
type Used struct {
	Files []Origin `json:"files"`
	Note  string   `json:"note,omitempty"`
}

// NewUsed is the configuration c was built from, with a note; nil when
// there is neither a file nor a note.
func NewUsed(c *Config, note string) *Used {
	if len(c.Files()) == 0 && note == "" {
		return nil
	}
	return &Used{Files: append([]Origin{}, c.Files()...), Note: note}
}

// Markdown is the Markdown that says so, each line between prefix and end
// ("" for nil).
func (u *Used) Markdown(prefix, end string) string {
	if u == nil {
		return ""
	}
	var b strings.Builder
	if len(u.Files) > 0 {
		var fs []string
		for _, f := range u.Files {
			if f.Source == SourceRepository {
				fs = append(fs, fmt.Sprintf("`%s` from `%.12s` (blob `%.12s`)", f.Path, f.Commit, f.Blob))
			} else {
				fs = append(fs, fmt.Sprintf("`--config %s`", f.Path))
			}
		}
		b.WriteString(prefix + "**Configuration:** built-in defaults, then " + strings.Join(fs, ", then ") + end)
	}
	if u.Note != "" {
		b.WriteString(prefix + "**Configuration edited:** " + u.Note + end)
	}
	return b.String()
}
