package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/cameron/code-evaluator/internal/hookinstall"
)

// hookTarget is one tool hooks can be installed for.
type hookTarget struct {
	// options checks the flags and turns them into installer options.
	options func(install bool, f hookFlags) (hookinstall.Options, error)
	// done is printed after an installation.
	done func(stdout io.Writer, o hookinstall.Options)
	// rel prints paths relative to the target's root.
	rel bool
}

var hookTargets = map[string]hookTarget{
	hookinstall.ToolClaudeCode: {options: claudeCodeOptions, done: claudeCodeDone, rel: true},
	hookinstall.ToolLegato:     {options: legatoOptions(legatoHookPlaces), done: legatoHookDone.print},
}

type hookFlags struct {
	dir, bin, config string
	copy             bool
}

// hookCmd installs or removes CodeEval's agent hooks, in the current project
// (Claude Code) or in Legato's managed-hooks folder.
func hookCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || (args[0] != "install" && args[0] != "uninstall") {
		fmt.Fprintln(stderr, "usage: codeeval hook install|uninstall --tool claude-code|legato [--dir PATH] [--bin PATH] [--config FILE] [--copy] [--dry-run]")
		return 2
	}
	action := args[0]
	var f hookFlags
	fs := flag.NewFlagSet("hook "+action, flag.ContinueOnError)
	fs.SetOutput(stderr)
	tool := fs.String("tool", "", "agent tool: claude-code or legato")
	fs.StringVar(&f.dir, "dir", "", "claude-code: a directory inside the project (hooks go in its git top level; default .); legato: the hook's folder (default ~/.legato/managed-hooks/codeeval)")
	fs.StringVar(&f.bin, "bin", "", "codeeval binary the hook runs (claude-code default: codeeval on PATH, else this binary; legato: the path the hook requires, instead of this install)")
	fs.StringVar(&f.config, "config", "", "claude-code: codeeval config file the hook passes to analyze")
	fs.BoolVar(&f.copy, "copy", false, "legato: write the hook's files instead of linking the installed release's legato-hook folder")
	dry := fs.Bool("dry-run", false, "show what would change without writing")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if *tool == "" || fs.NArg() > 0 {
		fmt.Fprintln(stderr, "hook "+action+" needs --tool claude-code or --tool legato")
		return 2
	}
	target, ok := hookTargets[*tool]
	if !ok {
		return fail(stderr, fmt.Errorf("unknown tool %q (supported: %s, %s)", *tool, hookinstall.ToolClaudeCode, hookinstall.ToolLegato))
	}
	o, err := target.options(action == "install", f)
	if err != nil {
		return fail(stderr, err)
	}
	o.DryRun = *dry
	run := hookinstall.Uninstall
	if action == "install" {
		run = hookinstall.Install
	}
	changes, err := run(*tool, o)
	if err != nil {
		return fail(stderr, err)
	}
	target.report(stdout, action == "install", o, changes)
	return 0
}

// report prints what an install or uninstall changed, then, after an
// install, what to know.
func (target hookTarget) report(stdout io.Writer, install bool, o hookinstall.Options, changes []hookinstall.Change) {
	verb := ""
	if o.DryRun {
		verb = "would be "
	}
	for _, c := range changes {
		path := c.Path
		if target.rel {
			path, _ = filepath.Rel(o.Root, c.Path)
		}
		fmt.Fprintf(stdout, "%s%-9s %s\n", verb, c.Action, path)
	}
	if install && !o.DryRun {
		target.done(stdout, o)
	}
}

func claudeCodeOptions(install bool, f hookFlags) (o hookinstall.Options, err error) {
	if f.copy {
		return o, fmt.Errorf("--copy applies to --tool legato only")
	}
	if f.dir == "" {
		f.dir = "."
	}
	if o.Root, err = gitTop(f.dir); err != nil || !install {
		return o, err
	}
	if o.Bin, err = hookBinary(f.bin); err != nil || f.config == "" {
		return o, err
	}
	o.Config, err = existingFile(f.config)
	return o, err
}

func claudeCodeDone(stdout io.Writer, o hookinstall.Options) {
	runs := "codeeval on PATH"
	if o.Bin != "" {
		runs = o.Bin
	}
	fmt.Fprintf(stdout, "\nInstalled the CodeEval hooks for Claude Code in %s (running %s).\n", o.Root, runs)
	fmt.Fprintln(stdout, "- SessionStart records the commit a session starts from and prints the check to run before pushing; Stop runs `codeeval analyze` from there (or from its last passing stop) and blocks once on introduced gate defects or on structure (an existing callable that grew as a hotspot, a new callable far above the threshold, a new clone, a new dependency violation or cycle; CODEEVAL_DEBT_FAIL_ON=net-debt brings back a debt budget), unless the pull request is already approved.")
	fmt.Fprintln(stdout, "- Escape hatches: CODEEVAL_HOOK=off, CODEEVAL_HOOK_MAX_BLOCKS (default 3), `codeeval-ignore <rule>: <reason>` comments.")
	fmt.Fprintln(stdout, "- New Claude Code sessions pick it up; commit .claude/ to share it with the team, or run `codeeval hook uninstall --tool claude-code` to remove it.")
}

// legatoPlaces are where a Legato install goes by default, and what it
// requires and links: the hook's, or the plugin's.
type legatoPlaces struct {
	dir     func() (string, error)
	install func() (path, link string, err error)
}

var legatoHookPlaces = legatoPlaces{hookinstall.LegatoDir, hookinstall.LegatoInstall}

func legatoOptions(p legatoPlaces) func(bool, hookFlags) (hookinstall.Options, error) {
	return func(install bool, f hookFlags) (o hookinstall.Options, err error) {
		if f.config != "" {
			return o, fmt.Errorf("--config does not apply to --tool legato")
		}
		if f.dir == "" {
			o.Root, err = p.dir()
		} else {
			o.Root, err = filepath.Abs(f.dir)
		}
		if err != nil || !install {
			return o, err
		}
		if f.bin != "" { // a pinned binary needs a manifest of its own
			o.Bin, err = existingFile(f.bin)
			o.Requires = o.Bin
			return o, err
		}
		o.Requires, o.Link, err = p.install()
		if f.copy {
			o.Link = ""
		}
		return o, err
	}
}

// legatoDone is what to know after installing for Legato: the hook's or the
// plugin's. In notes, {requires} is the path the install requires.
type legatoDone struct {
	what, folder string
	notes        []string
}

var legatoHookDone = legatoDone{"managed hook", "legato-hook", []string{
	"The hook requires {requires} (requires.paths). A Legato without requires.paths lists the hook as invalid and leaves it off: upgrade Legato first.",
	"Agents started from now on get it; turn it off in Settings > Agents > Managed hooks, or remove it with `codeeval hook uninstall --tool legato`.",
}}

func (d legatoDone) print(stdout io.Writer, o hookinstall.Options) {
	if o.Link != "" {
		fmt.Fprintf(stdout, "\nLinked the CodeEval %s for Legato: %s -> %s. It follows that release.\n", d.what, o.Root, o.Link)
	} else {
		fmt.Fprintf(stdout, "\nWrote the CodeEval %s for Legato in %s. Install again after upgrading codeeval: files do not follow it (a link to an installed release's %s folder would).\n", d.what, o.Root, d.folder)
	}
	for _, n := range d.notes {
		fmt.Fprintln(stdout, "- "+strings.ReplaceAll(n, "{requires}", o.Requires))
	}
	if name := filepath.Base(o.Root); name != "codeeval" {
		fmt.Fprintf(stdout, "- Legato names a %s after its folder: link this folder in as codeeval (it is %s here).\n", strings.TrimPrefix(d.what, "managed "), name)
	}
}

// existingFile is path made absolute; it must exist.
func existingFile(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	_, err = os.Stat(abs)
	return abs, err
}

// gitTop returns the git top level containing dir.
func gitTop(dir string) (string, error) {
	cmd := exec.Command("git", "-C", dir, "rev-parse", "--show-toplevel")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s is not inside a git repository", dir)
	}
	return strings.TrimSpace(string(out)), nil
}

// hookBinary picks the binary the hook runs: the --bin given, nothing when
// codeeval is on PATH, else this binary's absolute path.
func hookBinary(bin string) (string, error) {
	if bin != "" {
		return existingFile(bin)
	}
	if _, err := exec.LookPath("codeeval"); err == nil {
		return "", nil
	}
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(self)
}
