// Package transcript reads which files a Claude Code session edited from its
// transcript: JSON lines, one record per message, untrusted data.
package transcript

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// record is what is read of a transcript line.
type record struct {
	Type    string `json:"type"`
	Cwd     string `json:"cwd"`
	Message struct {
		Content json.RawMessage `json:"content"` // a string, or blocks
	} `json:"message"`
}

type block struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Input struct {
		FilePath     string `json:"file_path"`
		NotebookPath string `json:"notebook_path"`
	} `json:"input"`
}

// editors are the tools that write the file they name.
var editors = map[string]bool{"Edit": true, "MultiEdit": true, "Write": true, "NotebookEdit": true}

// Edited lists the files under root that the session of a transcript, or a
// subagent of it (<transcript without .jsonl>/subagents/), edited with an
// editing tool: slash-separated, relative to root and sorted. Files changed
// by a shell command are not known.
func Edited(path, root string) ([]string, error) {
	logs := []string{path}
	err := filepath.WalkDir(filepath.Join(strings.TrimSuffix(path, ".jsonl"), "subagents"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".jsonl") {
			logs = append(logs, p)
		}
		return err
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	root = resolve(root)
	files := map[string]bool{}
	for _, log := range logs {
		if err := readLog(log, func(p string) {
			if rel, err := filepath.Rel(root, resolve(p)); err == nil && filepath.IsLocal(rel) {
				files[filepath.ToSlash(rel)] = true
			}
		}); err != nil {
			return nil, err
		}
	}
	return slices.Sorted(maps.Keys(files)), nil
}

// readLog calls edited with the absolute path of each edit in one transcript.
func readLog(path string, edited func(string)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	in, known := bufio.NewReader(f), false
	for {
		line, err := in.ReadBytes('\n')
		var r record
		// A line that does not parse is one still being written.
		if json.Unmarshal(line, &r) == nil && r.Type != "" {
			known = true
			r.edits(edited)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if !known {
		return fmt.Errorf("%s is not a transcript CodeEval can read", path)
	}
	return nil
}

func (r record) edits(edited func(string)) {
	var blocks []block
	if !bytes.Contains(r.Message.Content, []byte(`"tool_use"`)) || json.Unmarshal(r.Message.Content, &blocks) != nil {
		return
	}
	for _, b := range blocks {
		p := b.Input.FilePath + b.Input.NotebookPath
		if b.Type != "tool_use" || !editors[b.Name] || p == "" {
			continue
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(r.Cwd, p)
		}
		edited(p)
	}
}

// resolve follows the links in the part of a path that exists: the file, or
// its folder, may be gone.
func resolve(p string) string {
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	dir := filepath.Dir(p)
	if dir == p {
		return p
	}
	return filepath.Join(resolve(dir), filepath.Base(p))
}
