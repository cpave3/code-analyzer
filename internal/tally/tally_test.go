package tally

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// Concurrent writers each add whole lines: none is lost or interleaved.
func TestAppendIsWholeLines(t *testing.T) {
	dir := filepath.Join(t.TempDir(), Folder)
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v := Vote{Check: "c", Vote: Up, Reason: strings.Repeat(fmt.Sprint(i%10), 400), Session: fmt.Sprint(i)}
			if err := AppendVote(dir, v); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	votes, skipped, err := ReadVotes(dir)
	if err != nil || skipped != 0 || len(votes) != 40 {
		t.Fatalf("%d votes, %d skipped: %v", len(votes), skipped, err)
	}
}

// Free text is bounded at a character boundary; bad lines are skipped and
// counted, not fatal; a missing file is empty.
func TestVotesAreBoundedAndBadLinesSkipped(t *testing.T) {
	dir := t.TempDir()
	if v, n, err := ReadVotes(dir); len(v) != 0 || n != 0 || err != nil {
		t.Fatalf("missing file: %v %d %v", v, n, err)
	}
	long := strings.Repeat("é", MaxReason) // 2 bytes each
	if err := AppendVote(dir, Vote{Check: "c", Vote: Down, Reason: "  " + long, Finding: strings.Repeat("f", 300)}); err != nil {
		t.Fatal(err)
	}
	f, _ := os.OpenFile(filepath.Join(dir, VotesFile), os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("{not json\n" + `{"check":"c","vote":"sideways"}` + "\n\n")
	f.Close()
	votes, skipped, err := ReadVotes(dir)
	if err != nil || skipped != 2 || len(votes) != 1 {
		t.Fatalf("%v %d %v", votes, skipped, err)
	}
	v := votes[0]
	if v.V != VoteVersion || len(v.Reason) != MaxReason || !strings.HasPrefix(v.Reason, "é") || len(v.Finding) != MaxFinding {
		t.Errorf("vote %+v (reason %d bytes)", v, len(v.Reason))
	}
}

// Only a regular file is a tally file: a FIFO (which would block), a
// symlink, a directory, or a folder that is a symlink is refused, at once,
// by writers and readers.
func TestOnlyRegularFiles(t *testing.T) {
	cases := map[string]func(dir string) error{
		"fifo":    func(dir string) error { return syscall.Mkfifo(filepath.Join(dir, VotesFile), 0o644) },
		"symlink": func(dir string) error { return os.Symlink("/etc/hostname", filepath.Join(dir, VotesFile)) },
		"dir":     func(dir string) error { return os.Mkdir(filepath.Join(dir, VotesFile), 0o755) },
	}
	for name, setup := range cases {
		dir := filepath.Join(t.TempDir(), Folder)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := setup(dir); err != nil {
			t.Fatal(err)
		}
		done := make(chan [2]error, 1)
		go func() {
			_, _, rerr := ReadVotes(dir)
			done <- [2]error{AppendVote(dir, Vote{Check: "c", Vote: Up, Reason: "r"}), rerr}
		}()
		select {
		case errs := <-done:
			for _, err := range errs {
				if err == nil || !strings.Contains(err.Error(), "not a regular file") {
					t.Errorf("%s: %v", name, err)
				}
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: blocked", name)
		}
	}
	link := filepath.Join(t.TempDir(), Folder)
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	if err := AppendVote(link, Vote{Check: "c", Vote: Up, Reason: "r"}); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Errorf("symlinked folder: %v", err)
	}
}
