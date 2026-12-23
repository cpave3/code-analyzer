package engine_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/engine"
	"github.com/cameron/code-evaluator/internal/index"
	"github.com/cameron/code-evaluator/internal/languages"
)

// treeRepo is a repository with files committed, and a writer into it.
func treeRepo(t *testing.T, files map[string]string) (dir string, write func(p, s string)) {
	t.Helper()
	dir = t.TempDir()
	write = func(p, s string) {
		t.Helper()
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git(t, dir, "init", "-q")
	for p, s := range files {
		write(p, s)
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "base")
	return dir, write
}

func evaluator(t *testing.T, dir string) *engine.Evaluator {
	t.Helper()
	ev, err := engine.New(engine.Options{RepoPath: dir, Config: config.Default(), Langs: languages.Default(), Untracked: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ev.Close)
	return ev
}

func worktree(t *testing.T, dir string) *index.Snapshot {
	t.Helper()
	s, err := evaluator(t, dir).WorktreeSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Assets are listed, and seen to change, without being opened: these cannot
// be, and a file that failed to open would be missing from the snapshot.
func TestWorktreeListsAssetsWithoutReadingThem(t *testing.T) {
	dir, write := treeRepo(t, map[string]string{"a.go": "package m\n", "img/a.png": "one", "snd/b.ogg": "one"})
	write("img/a.png", "changed")
	write("new.glb", "untracked")
	for _, p := range []string{"img/a.png", "new.glb"} {
		if err := os.Chmod(filepath.Join(dir, p), 0); err != nil {
			t.Fatal(err)
		}
	}
	ev := evaluator(t, dir)
	_, base, err := ev.ResolveSnapshot("HEAD")
	if err != nil {
		t.Fatal(err)
	}
	s, err := ev.WorktreeSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"img/a.png", "snd/b.ogg", "new.glb"} {
		if s.Files[p] == nil {
			t.Fatalf("%s is missing from the snapshot", p)
		}
		if _, err := s.Content(p); err == nil {
			t.Errorf("%s: an asset's content was given out", p)
		}
	}
	if s.Files["img/a.png"].Blob == base.Files["img/a.png"].Blob {
		t.Error("a modified asset looks unchanged")
	}
	if s.Files["snd/b.ogg"].Blob != base.Files["snd/b.ogg"].Blob {
		t.Error("an unmodified asset looks changed")
	}
	if cs, err := ev.ChangeSet(base, s); err != nil || cs.FileByPath("img/a.png") == nil || cs.FileByPath("new.glb") == nil {
		t.Errorf("changed assets should still be listed as changed: %+v %v", cs, err)
	}
}

// A file that is binary under a source extension (MPEG transport streams are
// .ts) is not parsed, committed or not.
func TestBinaryUnderASourceExtensionIsNotParsed(t *testing.T) {
	video := "G\x00" + strings.Repeat("function f() {}\n", 20)
	dir, write := treeRepo(t, map[string]string{"clip.ts": video})
	write("other.ts", video)
	s := worktree(t, dir)
	for _, p := range []string{"clip.ts", "other.ts"} {
		if f := s.Files[p]; f == nil || f.Parsed != nil || f.Class != "other" {
			t.Errorf("%s: want class other and not parsed, got %+v", p, f)
		}
	}
	if len(s.Diagnostics) != 0 {
		t.Errorf("a binary file is not a problem to report: %+v", s.Diagnostics)
	}
}

// What the working tree snapshot says is what is on disk: staged, unstaged,
// untracked and deleted files, text no adapter reads among them.
func TestWorktreeContentIsWhatIsOnDisk(t *testing.T) {
	dir, write := treeRepo(t, map[string]string{"same.go": "package m\n", "edit.go": "package m\n", "gone.go": "package m\n", "go.mod": "module m\n", "notes.json": "{}\n"})
	write("edit.go", "package m\n\nvar edited = 1\n")
	write("staged.go", "package m\n\nvar staged = 1\n")
	git(t, dir, "add", "staged.go")
	write("staged.go", "package m\n\nvar stagedThenEdited = 1\n")
	write("new.go", "package m\n\nvar fresh = 1\n")
	write("go.mod", "module other\n")
	write("notes.json", "{\"a\": 1}\n")
	os.Remove(filepath.Join(dir, "gone.go"))
	s := worktree(t, dir)
	if s.Files["gone.go"] != nil {
		t.Error("a deleted file is in the snapshot")
	}
	for _, p := range []string{"same.go", "edit.go", "staged.go", "new.go", "go.mod", "notes.json"} {
		want, _ := os.ReadFile(filepath.Join(dir, p))
		if got, err := s.Content(p); err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s: %q %v, want %q", p, got, err, want)
		}
	}
	// Source is judged as it was when the snapshot was made, whatever other
	// agents write meanwhile.
	write("edit.go", "package m\n\nvar later = 1\n")
	if got, _ := s.Content("edit.go"); !strings.Contains(string(got), "edited") {
		t.Errorf("edit.go changed under the snapshot: %q", got)
	}
}
