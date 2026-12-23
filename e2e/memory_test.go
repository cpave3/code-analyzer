package e2e

import (
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

// gitRepo is a repository at main, with files written into it by write.
func gitRepo(t *testing.T) (dir string, write func(p, s string)) {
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
	gitT(t, dir, "init", "-q", "-b", "main")
	return dir, write
}

func commitAll(t *testing.T, dir, msg string) {
	t.Helper()
	gitT(t, dir, "add", "-A")
	gitT(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", msg)
}

// Memory follows the code in the change, not the size of the checkout: 120
// MB of assets and data, a third of it modified, cost next to nothing.
func TestMemoryDoesNotFollowTheCheckout(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Maxrss is in kilobytes on Linux only")
	}
	dir, write := gitRepo(t)
	blob := make([]byte, 1<<20)
	rand.Read(blob)
	data := func(seed int) string {
		var b strings.Builder
		for i := range 40000 {
			fmt.Fprintf(&b, "  \"key%d\": %d,\n", i, i*seed)
		}
		return b.String()
	}
	for i := range 90 {
		write(fmt.Sprintf("assets/%d.part", i), fmt.Sprint(i)+string(blob))
	}
	for i := range 40 {
		write(fmt.Sprintf("data/%d.json", i), data(i+1))
	}
	write("a.go", "package m\n")
	commitAll(t, dir, "base")
	for i := range 40 {
		write(fmt.Sprintf("data/%d.json", i), data(i+1000))
	}
	write("a.go", "package m\n\nvar x = 1\n")
	c := exec.Command(binary, "analyze", "--repo", dir, "--base", "HEAD", "--working-tree", "--checks", "quick", "--no-cache", "--format", "none")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	peak := c.ProcessState.SysUsage().(*syscall.Rusage).Maxrss >> 10
	if peak > 100 {
		t.Errorf("peak memory %d MB for a one-line change in a 130 MB checkout", peak)
	}
}
