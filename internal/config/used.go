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
	// Revision is where the repository's file was read from when a
	// revision other than the evaluated one was named (--config-rev).
	Revision *ReadAt `json:"revision,omitempty"`
	Note     string  `json:"note,omitempty"`
}

// ReadAt is the revision the repository's file was read from: as given,
// resolved, and whether it has the file.
type ReadAt struct {
	Ref    string `json:"ref"`
	Commit string `json:"commit"`
	Found  bool   `json:"found"`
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
	if r := u.Revision; r != nil {
		at := fmt.Sprintf("`%s` (`%.12s`)", r.Ref, r.Commit)
		if strings.HasPrefix(r.Commit, r.Ref) {
			at = fmt.Sprintf("`%.12s`", r.Commit)
		}
		b.WriteString(prefix + "**Configuration revision:** `" + RepoFile + "` is read at " + at + " (`--config-rev`)")
		if !r.Found {
			b.WriteString(", which has none")
		}
		b.WriteString(end)
	}
	if u.Note != "" {
		b.WriteString(prefix + "**Configuration edited:** " + u.Note + end)
	}
	return b.String()
}
