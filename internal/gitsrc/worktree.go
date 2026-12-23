package gitsrc

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// MaxUntrackedBytes bounds untracked files read in worktree mode.
const MaxUntrackedBytes = 8 << 20

// Read is how much ListWorktree does with a modified or untracked file.
type Read int

const (
	ReadNone Read = iota // never opened: listed by its size and modification time
	ReadHash             // read to compute its blob id, then dropped
	ReadKeep             // read, and its content returned
)

// ListWorktree lists the regular files in the working tree: tracked ones, and
// with untracked those Git neither tracks nor ignores (.gitignore,
// .git/info/exclude, core.excludesFile), up to MaxUntrackedBytes each.
// Ignored files are never read, and symlinks are skipped.
//
// A tracked file Git finds unmodified is not opened: its blob is the
// index's. Of the others, read says what to do with each, by path and size,
// and the contents it keeps are returned by blob id. So what is held is the
// size of the source that changed, not of the checkout.
func (r *Repo) ListWorktree(untracked bool, read func(path string, size int64) Read) ([]Entry, map[string][]byte, error) {
	files, err := r.worktreePaths(untracked)
	if err != nil {
		return nil, nil, err
	}
	var entries []Entry
	contents := map[string][]byte{}
	for _, f := range files {
		full := filepath.Join(r.Path, filepath.FromSlash(f.path))
		fi, err := os.Lstat(full)
		if err != nil || !fi.Mode().IsRegular() || (f.untracked && fi.Size() > MaxUntrackedBytes) {
			continue // deleted in the worktree, or not content we analyse
		}
		e := Entry{Path: f.path, Mode: "100644", Blob: f.blob, Size: fi.Size()}
		if fi.Mode()&0o111 != 0 {
			e.Mode = "100755"
		}
		if f.blob == "" {
			data, ok := readChanged(&e, full, fi, read(f.path, fi.Size()))
			if !ok {
				continue
			}
			if data != nil {
				contents[e.Blob] = data
			}
		}
		entries = append(entries, e)
	}
	return entries, contents, nil
}

// readChanged fills in the entry of a file whose content is only on disk, and
// returns that content when it is to be kept. ok is false when the file
// cannot be read.
func readChanged(e *Entry, full string, fi os.FileInfo, how Read) (keep []byte, ok bool) {
	e.OnDisk = true
	e.Blob = fmt.Sprintf("unread:%d:%d", fi.Size(), fi.ModTime().UnixNano())
	if how == ReadNone {
		return nil, true
	}
	data, binary, err := readText(full)
	if err != nil {
		return nil, false
	}
	if binary {
		e.Binary = true
		return nil, true
	}
	e.Blob, e.Size = BlobID(data), int64(len(data))
	if how == ReadKeep {
		return data, true
	}
	return nil, true
}

// binaryHead is how much of a file tells whether it is binary (as Git does).
const binaryHead = 8000

// IsBinary reports whether content is binary: a NUL byte near its start.
func IsBinary(data []byte) bool {
	return bytes.IndexByte(data[:min(len(data), binaryHead)], 0) >= 0
}

// readText reads a file, or only its head when that shows it is binary.
func readText(path string) (data []byte, binary bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	head := make([]byte, binaryHead)
	n, err := io.ReadFull(f, head)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, false, err
	}
	if IsBinary(head[:n]) {
		return nil, true, nil
	}
	rest, err := io.ReadAll(f)
	return append(head[:n:n], rest...), false, err
}

// worktreePath is a file that may be in the working tree, with its blob in
// the index when Git finds it unmodified.
type worktreePath struct {
	path, blob string
	untracked  bool
}

// worktreePaths lists tracked files and, with untracked, the others that are
// not ignored, each once.
func (r *Repo) worktreePaths(untracked bool) ([]worktreePath, error) {
	index, err := r.run("ls-files", "-z", "--cached", "--stage", "--full-name")
	if err != nil {
		return nil, err
	}
	dirty, err := r.run("diff-files", "-z", "--name-only", "--ignore-submodules")
	if err != nil {
		return nil, err
	}
	modified := map[string]bool{}
	for _, p := range strings.Split(string(dirty), "\x00") {
		modified[p] = true
	}
	var out []worktreePath
	seen := map[string]bool{"": true}
	for _, rec := range strings.Split(string(index), "\x00") {
		meta, path, _ := strings.Cut(rec, "\t")
		if seen[path] {
			continue // a conflicted file has an entry per side
		}
		seen[path] = true
		f := worktreePath{path: path}
		if fields := strings.Fields(meta); !modified[path] && len(fields) > 1 {
			f.blob = fields[1]
		}
		out = append(out, f)
	}
	if !untracked {
		return out, nil
	}
	others, err := r.run("ls-files", "-z", "--others", "--exclude-standard", "--full-name")
	if err != nil {
		return nil, err
	}
	for _, path := range strings.Split(string(others), "\x00") {
		if !seen[path] {
			out = append(out, worktreePath{path: path, untracked: true})
		}
	}
	return out, nil
}

// ReadWorktreeFile reads a file of the working tree as it is now.
func (r *Repo) ReadWorktreeFile(path string) ([]byte, error) {
	return os.ReadFile(filepath.Join(r.Path, filepath.FromSlash(path)))
}
