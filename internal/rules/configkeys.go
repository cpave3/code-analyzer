package rules

import (
	"bytes"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/cameron/code-evaluator/internal/model"
)

// KeyRead is a configuration key read by its literal name in source.
type KeyRead struct {
	Key    string
	Symbol string // enclosing declaration
	Line   int
}

// declared is what the configured declaration files declare, or why they
// cannot be read.
type declared struct {
	keys  map[string]bool
	files string
	why   string
}

// UndeclaredKeys reports each read, in a production file, of a key that no
// configured declaration file declares. Without a declaration file, or when
// one is not in the snapshot, the rule is unavailable.
func UndeclaredKeys(c *Context, reads func(*File) []KeyRead) {
	d := declarations(c)
	if d.why != "" {
		c.Unavailable(d.why)
		return
	}
	for _, f := range c.Files {
		if f.Class != model.ClassSource {
			continue
		}
		for _, r := range reads(f) {
			if !d.keys[r.Key] {
				c.Report(Finding{File: f.Path, Line: r.Line, Symbol: r.Symbol, Key: r.Symbol + "|env:" + r.Key,
					Message: fmt.Sprintf("reads the configuration key %s, which %s does not declare", r.Key, d.files)})
			}
		}
	}
}

func declarations(c *Context) *declared {
	return c.Memo("config:declarations", func() any {
		var files []string
		if c.Config != nil {
			files = c.Config.ConfigKeys.Declarations
		}
		if len(files) == 0 {
			return &declared{why: "no declaration file is configured (configKeys.declarations in the CodeEval config)"}
		}
		d := &declared{keys: map[string]bool{}}
		var names []string
		for _, p := range files {
			p = path.Clean(p)
			names = append(names, p)
			data, err := c.ReadFile(p)
			if _, found := slices.BinarySearch(c.AllPaths, p); !found || err != nil {
				return &declared{why: "the declaration file " + p + " is not in this snapshot"}
			}
			for _, k := range DotenvKeys(data) {
				d.keys[k] = true
			}
		}
		d.files = strings.Join(names, ", ")
		return d
	}).(*declared)
}

// dotenvRe matches a dotenv assignment, also commented out (# KEY=value):
// example files list optional keys that way.
var dotenvRe = regexp.MustCompile(`^\s*(?:#\s*)?(?:export\s+)?([A-Za-z_][A-Za-z0-9_.]*)\s*=`)

// DotenvKeys lists the keys a dotenv file assigns, commented-out assignments
// included. Other comments declare nothing.
func DotenvKeys(data []byte) []string {
	var out []string
	for _, l := range bytes.Split(data, []byte{'\n'}) {
		if m := dotenvRe.FindSubmatch(l); m != nil {
			out = append(out, string(m[1]))
		}
	}
	return out
}
