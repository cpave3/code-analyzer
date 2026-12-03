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

// ToolLegato installs a Legato managed hook, or a Legato plugin: each a
// folder of its own outside any repository, holding its manifest and the
// files it runs.
const ToolLegato = "legato"

type legatoFile struct {
	name string
	mode os.FileMode
}

// legatoKind is one thing CodeEval installs into Legato: where its files are
// embedded and released, its manifest, and the mark that opens every
// manifest CodeEval writes, which tells its folder from one somebody else
// made.
type legatoKind struct {
	what     string // "hook" or "plugin", for messages
	manifest string
	mark     string
	embedded string // folder in integrations.Files
	release  string // folder in a release, beside the binary
	parent   string // Legato's folder for these, under ~/.legato
	files    []legatoFile
	// pinBin writes a pinned binary into the manifest (nil: requiring it is
	// enough).
	pinBin func(content, bin string) (string, error)
}

var legatoHook = legatoKind{
	what:     "hook",
	manifest: "HOOK.yaml",
	mark:     "# Written by `codeeval hook install --tool legato`",
	embedded: "legato",
	release:  "legato-hook",
	parent:   "managed-hooks",
	files:    []legatoFile{{"HOOK.yaml", 0o644}, {"stop-analyze.sh", 0o755}},
	// A hook's command runs in a shell with the hook's environment.
	pinBin: func(content, bin string) (string, error) {
		cmd := "CODEEVAL_BIN=" + shellQuote(bin) + " ./stop-analyze.sh"
		return setYAML(content, "command: ./stop-analyze.sh", "command: ", cmd)
	},
}

// legatoPlugin's action finds the binary through the path it requires,
// which is the pinned binary itself.
var legatoPlugin = legatoKind{
	what:     "plugin",
	manifest: "PLUGIN.yaml",
	mark:     "# Written by `codeeval plugin install --tool legato`",
	embedded: "legato-plugin",
	release:  "legato-plugin",
	parent:   "plugins",
	files:    []legatoFile{{"PLUGIN.yaml", 0o644}, {"run.sh", 0o755}, {"index.html", 0o644}},
}

// LegatoDir is where Legato looks for the hook unless its managed_hooks.dir
// was changed.
func LegatoDir() (string, error) { return legatoHook.dir() }

// LegatoPluginDir is where Legato looks for the plugin unless its
// plugins.dir was changed.
func LegatoPluginDir() (string, error) { return legatoPlugin.dir() }

func (k legatoKind) dir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".legato", k.parent, "codeeval"), nil
}

// legatoStandard is the path the embedded HOOK.yaml requires, which is also a
// release's: a release cannot know where it will be installed.
const legatoStandard = "~/.local/share/codeeval/current"

// LegatoInstall is what a hook for the running binary requires; see
// legatoKind.install.
func LegatoInstall() (path, link string, err error) { return legatoHook.install() }

// LegatoPluginInstall is the same for the plugin.
func LegatoPluginInstall() (path, link string, err error) { return legatoPlugin.install() }

// install is what a hook or plugin for the running binary requires: its release's
// folder (through a `current` link to it, so the hook follows upgrades), else
// the binary alone, since Legato makes what a hook requires read-only and
// agents may build in the binary's folder. link is the release's legato-hook
// folder (or legato-plugin) when linking that will do: its manifest requires
// legatoStandard, so only when that leads to this release.
func (k legatoKind) install() (path, link string, err error) {
	exe, err := os.Executable()
	if err != nil {
		return "", "", err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return "", "", err
	}
	dir := filepath.Dir(exe)
	released, err := k.own(filepath.Join(dir, k.release))
	if err != nil || !released || filepath.Base(exe) != "codeeval" {
		return exe, "", err
	}
	if home, err := os.UserHomeDir(); err == nil {
		standard := filepath.Join(home, strings.TrimPrefix(legatoStandard, "~"))
		if leadsTo(standard, dir) {
			return standard, filepath.Join(standard, k.release), nil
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

// own reports whether dir holds CodeEval's manifest. A folder with another
// one is an error: it is never overwritten or removed.
func (k legatoKind) own(dir string) (bool, error) {
	path := filepath.Join(dir, k.manifest)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !bytes.HasPrefix(data, []byte(k.mark)) {
		return false, fmt.Errorf("%s was not written by codeeval; leaving %s alone", path, dir)
	}
	return true, nil
}

// content is an embedded file as installed: the manifest requires
// o.Requires, and a hook's command carries the pinned binary, when there is
// one.
func (k legatoKind) content(name string, o Options) ([]byte, error) {
	data, err := integrations.Files.ReadFile(k.embedded + "/" + name)
	if err != nil || name != k.manifest {
		return data, err
	}
	content := string(data)
	if o.Requires != "" {
		if content, err = setYAML(content, "path: "+legatoStandard, "path: ", o.Requires); err != nil {
			return nil, err
		}
	}
	if o.Bin != "" && k.pinBin != nil {
		if content, err = k.pinBin(content, o.Bin); err != nil {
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

// put puts the hook's or plugin's folder at o.Root: a link to o.Link, or
// files. It takes the place of an earlier CodeEval install of either kind.
func (k legatoKind) put(o Options) ([]Change, error) {
	own, err := k.own(o.Root)
	if err != nil {
		return nil, err
	}
	to := linkTarget(o.Root)
	if to != "" && !own {
		if _, err := os.Stat(o.Root); err == nil {
			return nil, fmt.Errorf("%s is a link to %s, which holds no CodeEval %s; leaving it alone", o.Root, to, k.what)
		}
	}
	if to == "" && !own {
		if err := k.noFiles(o.Root); err != nil {
			return nil, err
		}
	}
	if o.Link != "" && to == o.Link {
		return []Change{{Path: o.Root, Action: "unchanged"}}, nil
	}
	if o.Link != "" {
		return k.link(o)
	}
	return k.copy(o, to != "")
}

// noFiles refuses a folder without CodeEval's manifest that holds a file of
// a name the install would replace.
func (k legatoKind) noFiles(dir string) error {
	for _, f := range k.files {
		path := filepath.Join(dir, f.name)
		if _, err := os.Lstat(path); err == nil {
			return fmt.Errorf("%s was not written by codeeval; leaving %s alone", path, dir)
		}
	}
	return nil
}

func (k legatoKind) link(o Options) ([]Change, error) {
	var changes []Change
	if _, err := os.Lstat(o.Root); err == nil {
		paths, err := k.paths(o.Root)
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

// copy writes the hook's or plugin's files, replacing a link rather than
// writing through it.
func (k legatoKind) copy(o Options, replaceLink bool) (changes []Change, err error) {
	if replaceLink {
		if changes, err = removePaths([]string{o.Root}, o.DryRun); err != nil {
			return nil, err
		}
	}
	for _, f := range k.files {
		path := filepath.Join(o.Root, f.name)
		data, err := k.content(f.name, o)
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

// paths are what removing the hook or plugin at dir removes, in order: the
// link itself, never what it leads to; or CodeEval's files, and dir too when
// it then holds nothing else.
func (k legatoKind) paths(dir string) ([]string, error) {
	if linkTarget(dir) != "" {
		return []string{dir}, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, f := range k.files {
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

// remove removes the hook or plugin when it is CodeEval's. Files it did not
// write are kept.
func (k legatoKind) remove(o Options) ([]Change, error) {
	own, err := k.own(o.Root)
	if err != nil || !own {
		return nil, err
	}
	paths, err := k.paths(o.Root)
	if err != nil {
		return nil, err
	}
	return removePaths(paths, o.DryRun)
}

// InstallPlugin writes CodeEval's plugin for a tool; only Legato has
// plugins. Running it again updates in place.
func InstallPlugin(tool string, o Options) ([]Change, error) {
	return pluginStep(tool, legatoPlugin.put, o)
}

// UninstallPlugin removes what InstallPlugin wrote.
func UninstallPlugin(tool string, o Options) ([]Change, error) {
	return pluginStep(tool, legatoPlugin.remove, o)
}

func pluginStep(tool string, step func(Options) ([]Change, error), o Options) ([]Change, error) {
	if tool != ToolLegato {
		return nil, fmt.Errorf("unknown tool %q (supported: %s)", tool, ToolLegato)
	}
	return step(o)
}
