package hookinstall

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/cameron/code-evaluator/integrations"
)

// ToolLegato installs a Legato managed hook: a folder of its own outside any
// repository, holding HOOK.yaml and the script it runs.
const ToolLegato = "legato"

// legatoMark opens every HOOK.yaml CodeEval writes: what tells its folder
// from one somebody else made.
const legatoMark = "# Written by `codeeval hook install --tool legato`"

const legatoManifest = "HOOK.yaml"

var legatoFiles = []struct {
	name string
	mode os.FileMode
}{
	{legatoManifest, 0o644},
	{"stop-analyze.sh", 0o755},
}

// LegatoDir is where Legato looks for the hook unless its managed_hooks.dir
// was changed.
func LegatoDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".legato", "managed-hooks", "codeeval"), nil
}

// legatoStandard is the path the embedded HOOK.yaml requires, which is also a
// release's: a release cannot know where it will be installed.
const legatoStandard = "~/.local/share/codeeval/current"

// LegatoInstall is what a hook for the running binary requires: its release's
// folder (through a `current` link to it, so the hook follows upgrades), else
// the binary alone, since Legato makes what a hook requires read-only and
// agents may build in the binary's folder. link is the release's legato-hook
// folder when linking that will do: its manifest requires legatoStandard, so
// only when that leads to this release.
func LegatoInstall() (path, link string, err error) {
	exe, err := os.Executable()
	if err != nil {
		return "", "", err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return "", "", err
	}
	dir := filepath.Dir(exe)
	released, err := ownLegatoFolder(filepath.Join(dir, "legato-hook"))
	if err != nil || !released || filepath.Base(exe) != "codeeval" {
		return exe, "", err
	}
	if home, err := os.UserHomeDir(); err == nil {
		standard := filepath.Join(home, strings.TrimPrefix(legatoStandard, "~"))
		if leadsTo(standard, dir) {
			return standard, filepath.Join(standard, "legato-hook"), nil
		}
	}
	if current := filepath.Join(filepath.Dir(dir), "current"); leadsTo(current, dir) {
		return current, "", nil
	}
	return dir, "", nil
}

func leadsTo(path, dir string) bool {
	to, err := filepath.EvalSymlinks(path)
	return err == nil && to == dir
}

// linkTarget is where a link leads, "" for anything else.
func linkTarget(path string) string {
	to, err := os.Readlink(path)
	if err != nil {
		return ""
	}
	return to
}

// ownLegatoFolder reports whether dir holds CodeEval's manifest. A folder
// with another one is an error: it is never overwritten or removed.
func ownLegatoFolder(dir string) (bool, error) {
	path := filepath.Join(dir, legatoManifest)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !bytes.HasPrefix(data, []byte(legatoMark)) {
		return false, fmt.Errorf("%s was not written by codeeval; leaving %s alone", path, dir)
	}
	return true, nil
}

// legatoContent is an embedded file as installed: the manifest requires
// o.Requires, and its command carries the pinned binary, when there is one.
func legatoContent(name string, o Options) ([]byte, error) {
	data, err := integrations.Files.ReadFile("legato/" + name)
	if err != nil || name != legatoManifest {
		return data, err
	}
	content := string(data)
	if o.Requires != "" {
		if content, err = setYAML(content, "path: "+legatoStandard, "path: ", o.Requires); err != nil {
			return nil, err
		}
	}
	if o.Bin != "" {
		cmd := "CODEEVAL_BIN=" + shellQuote(o.Bin) + " ./stop-analyze.sh"
		if content, err = setYAML(content, "command: ./stop-analyze.sh", "command: ", cmd); err != nil {
			return nil, err
		}
	}
	return []byte(content), nil
}

// setYAML replaces the field old with key and value. A JSON string is a YAML
// one, so any value can be written.
func setYAML(content, old, key, value string) (string, error) {
	quoted, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return strings.Replace(content, old, key+string(quoted), 1), nil
}

// installLegato puts the managed hook's folder at o.Root: a link to o.Link,
// or files. It takes the place of an earlier CodeEval install of either kind.
func installLegato(o Options) ([]Change, error) {
	own, err := ownLegatoFolder(o.Root)
	if err != nil {
		return nil, err
	}
	to := linkTarget(o.Root)
	if to != "" && !own {
		if _, err := os.Stat(o.Root); err == nil {
			return nil, fmt.Errorf("%s is a link to %s, which holds no CodeEval hook; leaving it alone", o.Root, to)
		}
	}
	if to == "" && !own {
		if err := noLegatoFiles(o.Root); err != nil {
			return nil, err
		}
	}
	if o.Link != "" && to == o.Link {
		return []Change{{Path: o.Root, Action: "unchanged"}}, nil
	}
	if o.Link != "" {
		return linkLegato(o)
	}
	return copyLegato(o, to != "")
}

// noLegatoFiles refuses a folder without CodeEval's manifest that holds a
// file of a name the install would replace.
func noLegatoFiles(dir string) error {
	for _, f := range legatoFiles {
		path := filepath.Join(dir, f.name)
		if _, err := os.Lstat(path); err == nil {
			return fmt.Errorf("%s was not written by codeeval; leaving %s alone", path, dir)
		}
	}
	return nil
}

func linkLegato(o Options) ([]Change, error) {
	var changes []Change
	if _, err := os.Lstat(o.Root); err == nil {
		paths, err := legatoPaths(o.Root)
		if err != nil {
			return nil, err
		}
		if len(paths) == 0 || paths[len(paths)-1] != o.Root {
			return nil, fmt.Errorf("%s holds files codeeval did not write; move them, or install with --copy", o.Root)
		}
		if changes, err = removePaths(paths, o.DryRun); err != nil {
			return nil, err
		}
	}
	changes = append(changes, Change{Path: o.Root, Action: "linked"})
	if o.DryRun {
		return changes, nil
	}
	if err := os.MkdirAll(filepath.Dir(o.Root), 0o755); err != nil {
		return nil, err
	}
	return changes, os.Symlink(o.Link, o.Root)
}

// copyLegato writes the hook's files, replacing a link rather than writing
// through it.
func copyLegato(o Options, replaceLink bool) (changes []Change, err error) {
	if replaceLink {
		if changes, err = removePaths([]string{o.Root}, o.DryRun); err != nil {
			return nil, err
		}
	}
	for _, f := range legatoFiles {
		path := filepath.Join(o.Root, f.name)
		data, err := legatoContent(f.name, o)
		if err != nil {
			return nil, err
		}
		ch := Change{Path: path, Action: "created"}
		if !replaceLink || !o.DryRun { // a dry run still has the link in the way
			if ch, err = writeIfChanged(path, data, f.mode, o.DryRun); err != nil {
				return nil, err
			}
		}
		changes = append(changes, ch)
	}
	return changes, nil
}

// legatoPaths are what removing the hook at dir removes, in order: the link
// itself, never what it leads to; or CodeEval's files, and dir too when it
// then holds nothing else.
func legatoPaths(dir string) ([]string, error) {
	if linkTarget(dir) != "" {
		return []string{dir}, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, f := range legatoFiles {
		p := filepath.Join(dir, f.name)
		if _, err := os.Lstat(p); err == nil {
			paths = append(paths, p)
		}
	}
	if len(entries) == len(paths) {
		paths = append(paths, dir)
	}
	return paths, nil
}

func removePaths(paths []string, dry bool) ([]Change, error) {
	var changes []Change
	for _, p := range paths {
		if !dry {
			if err := os.Remove(p); err != nil {
				return nil, err
			}
		}
		changes = append(changes, Change{Path: p, Action: "removed"})
	}
	return changes, nil
}

// uninstallLegato removes the hook when it is CodeEval's. Files it did not
// write are kept.
func uninstallLegato(o Options) ([]Change, error) {
	own, err := ownLegatoFolder(o.Root)
	if err != nil || !own {
		return nil, err
	}
	paths, err := legatoPaths(o.Root)
	if err != nil {
		return nil, err
	}
	return removePaths(paths, o.DryRun)
}
