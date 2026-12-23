package transcript

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func use(tool, key, path string) string {
	return fmt.Sprintf(`{"type":"assistant","cwd":"/elsewhere","message":{"content":[{"type":"text","text":"\"tool_use\""},{"type":"tool_use","name":%q,"input":{%q:%q}}]}}`+"\n", tool, key, path)
}

// The files a session edited are those its Edit, Write and NotebookEdit calls
// name, its subagents' among them, inside the repository however the path is
// spelled. What it only read, or ran, is not its work.
func TestEdited(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "repo")
	link := filepath.Join(tmp, "link")
	log := filepath.Join(tmp, "s1.jsonl")
	for _, d := range []string{filepath.Join(root, "pkg"), filepath.Join(tmp, "s1/subagents/deep")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	write := func(p, s string) {
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(log, `{"type":"user","message":{"content":"a plain string"}}`+"\n"+
		use("Edit", "file_path", root+"/pkg/a.go")+
		use("Edit", "file_path", root+"/pkg/a.go")+
		use("Write", "file_path", link+"/gone/dir/b.go")+ // through a link, in a folder since removed
		use("NotebookEdit", "notebook_path", root+"/n.ipynb")+
		use("Read", "file_path", root+"/read.go")+
		use("Bash", "command", root+"/ran.go")+
		use("Write", "file_path", tmp+"/repo-other/c.go")+
		`{"type":"assistant","cwd":"`+root+`/pkg","message":{"content":[{"type":"tool_use","name":"Edit","input":{"file_path":"rel.go"}}]}}`+"\n"+
		`{"type":"assistant","message":{"cont`) // still being written
	write(filepath.Join(tmp, "s1/subagents/agent-1.jsonl"), use("Write", "file_path", root+"/sub.go"))
	write(filepath.Join(tmp, "s1/subagents/deep/agent-2.jsonl"), use("Edit", "file_path", root+"/deep.go"))
	write(filepath.Join(tmp, "s2.jsonl"), use("Write", "file_path", root+"/another-session.go"))

	got, err := Edited(log, root)
	want := []string{"deep.go", "gone/dir/b.go", "n.ipynb", "pkg/a.go", "pkg/rel.go", "sub.go"}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("got %v %v\nwant %v", got, err, want)
	}
}

// A file that is not a transcript is an error, not a session without edits,
// so that a change of format does not silently check nothing.
func TestEditedRefusesWhatIsNotATranscript(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.jsonl")
	for _, content := range []string{"", "plain text\n", "{\"a\": 1}\n"} {
		os.WriteFile(p, []byte(content), 0o644)
		if got, err := Edited(p, "/"); err == nil {
			t.Errorf("%q: got %v, want an error", content, got)
		}
	}
	if _, err := Edited(p+".missing", "/"); err == nil {
		t.Error("a missing transcript should be an error")
	}
}
