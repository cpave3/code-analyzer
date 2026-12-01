// Package tally records what people and agents make of CodeEval's checks,
// for a person to read: votes (was a check useful?) and, per hook run, the
// items a check raised, from which what became of them is worked out.
//
// Both are JSON lines files in <common git dir>/codeeval/, shared by every
// worktree of a clone. They are written by `codeeval vote` and `analyze
// --tally`, read by `codeeval votes` and the dashboard, and read by no
// check: nothing in them changes what CodeEval reports or fails.
package tally

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/cameron/code-evaluator/internal/gitsrc"
)

// Files, in Folder under the common git directory.
const (
	Folder     = "codeeval"
	VotesFile  = "votes.jsonl"
	RaisedFile = "raised.jsonl"
)

// Record versions, the "v" of every line. Version 2 runs say what they
// evaluated (tier, scope, configuration, skipped checks) and where each
// item is; version 1 run lines are still read, as runs that evaluated
// everything.
const (
	VoteVersion = 1
	RunVersion  = 2
)

// Bounds on free text, in bytes (cut at a character boundary).
const (
	MaxReason  = 500
	MaxFinding = 200
	MaxSession = 200
)

// Vote values.
const (
	Up   = "up"
	Down = "down"
)

// Vote is one opinion of a check.
type Vote struct {
	V       int    `json:"v"`
	Check   string `json:"check"`
	Vote    string `json:"vote"` // up | down
	Reason  string `json:"reason"`
	Finding string `json:"finding"` // free text: a judgement item id, file:line
	Commit  string `json:"commit"`  // HEAD when the vote was cast ("" without commits)
	Time    string `json:"time"`    // RFC 3339, UTC
	Session string `json:"session"` // CLAUDE_CODE_SESSION_ID, else LEGATO_EXECUTION_ID
	Model   string `json:"model"`   // AGENT_MODEL
	Harness string `json:"harness"` // AGENT_HARNESS
}

// Dir is the tally folder of the repository at path: <common git
// dir>/codeeval. It is not created.
func Dir(path string) (string, error) {
	repo, err := gitsrc.Open(path)
	if err != nil {
		return "", err
	}
	defer repo.Close()
	common, err := repo.CommonDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(common, Folder), nil
}

// Cut shortens s to at most n bytes, at a character boundary.
func Cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// Clean bounds a vote's free text.
func (v Vote) Clean() Vote {
	v.V = VoteVersion
	v.Reason = Cut(strings.TrimSpace(v.Reason), MaxReason)
	v.Finding = Cut(strings.TrimSpace(v.Finding), MaxFinding)
	v.Session = Cut(v.Session, MaxSession)
	return v
}

// appendLine adds one JSON line to dir/name in a single write to a file
// opened for appending, so lines from concurrent writers never interleave.
// The folder and the file must be a real directory and a regular file.
func appendLine(dir, name string, rec any) error {
	line, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if fi, err := os.Lstat(dir); err == nil && !fi.IsDir() {
		return fmt.Errorf("%s is not a directory", dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := openRegular(filepath.Join(dir, name), os.O_WRONLY|os.O_APPEND|os.O_CREATE)
	if err != nil {
		return err
	}
	_, err = f.Write(append(line, '\n'))
	return errors.Join(err, f.Close())
}

// openRegular opens path only as a regular file: a symlink, FIFO, device or
// directory is refused, and opening never blocks (a FIFO without a reader
// or writer would).
func openRegular(path string, flag int) (*os.File, error) {
	if fi, err := os.Lstat(path); err == nil && !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	f, err := os.OpenFile(path, flag|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0o644)
	if err != nil {
		return nil, err
	}
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() { // replaced since the check
		f.Close()
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	return f, nil
}

// AppendVote records a vote.
func AppendVote(dir string, v Vote) error { return appendLine(dir, VotesFile, v.Clean()) }

// readLines decodes each line of dir/name with keep, which reports whether
// the line is a valid record. A missing file is empty; lines that are not
// valid are counted and skipped, so one bad write does not hide the rest.
func readLines(dir, name string, keep func([]byte) bool) (skipped int, err error) {
	f, err := openRegular(filepath.Join(dir, name), os.O_RDONLY)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	data, err := io.ReadAll(f)
	f.Close()
	if err != nil {
		return 0, err
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(nil, len(data)+1)
	for sc.Scan() {
		if line := bytes.TrimSpace(sc.Bytes()); len(line) > 0 && !keep(line) {
			skipped++
		}
	}
	return skipped, sc.Err()
}

// ReadVotes reads the votes in dir, in the order they were cast.
func ReadVotes(dir string) ([]Vote, int, error) {
	var out []Vote
	skipped, err := readLines(dir, VotesFile, func(line []byte) bool {
		var v Vote
		if json.Unmarshal(line, &v) != nil || v.Check == "" || v.Vote != Up && v.Vote != Down {
			return false
		}
		out = append(out, v)
		return true
	})
	if err != nil {
		return nil, 0, fmt.Errorf("%s: %w", VotesFile, err)
	}
	return out, skipped, nil
}
