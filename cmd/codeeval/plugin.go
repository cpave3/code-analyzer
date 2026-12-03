package main

import (
	"flag"
	"fmt"
	"io"
	"path/filepath"

	"github.com/cameron/code-evaluator/internal/hookinstall"
)

var legatoPluginTarget = hookTarget{
	options: legatoOptions(legatoPlaces{hookinstall.LegatoPluginDir, hookinstall.LegatoPluginInstall}),
	done:    legatoPluginDone,
}

// pluginCmd installs or removes CodeEval's Legato plugin: a CodeEval button
// on an agent's view that opens the report on its changes.
func pluginCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || (args[0] != "install" && args[0] != "uninstall") {
		fmt.Fprintln(stderr, "usage: codeeval plugin install|uninstall --tool legato [--dir PATH] [--bin PATH] [--copy] [--dry-run]")
		return 2
	}
	action := args[0]
	var f hookFlags
	fs := flag.NewFlagSet("plugin "+action, flag.ContinueOnError)
	fs.SetOutput(stderr)
	tool := fs.String("tool", "", "agent tool: legato")
	fs.StringVar(&f.dir, "dir", "", "the plugin's folder (default ~/.legato/plugins/codeeval)")
	fs.StringVar(&f.bin, "bin", "", "codeeval binary the plugin runs (default: this install)")
	fs.BoolVar(&f.copy, "copy", false, "write the plugin's files instead of linking the installed release's legato-plugin folder")
	dry := fs.Bool("dry-run", false, "show what would change without writing")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if *tool != hookinstall.ToolLegato || fs.NArg() > 0 {
		fmt.Fprintln(stderr, "plugin "+action+" needs --tool legato")
		return 2
	}
	o, err := legatoPluginTarget.options(action == "install", f)
	if err != nil {
		return fail(stderr, err)
	}
	o.DryRun = *dry
	run := hookinstall.UninstallPlugin
	if action == "install" {
		run = hookinstall.InstallPlugin
	}
	return installed(action, *tool, o, legatoPluginTarget, run, stdout, stderr)
}

func legatoPluginDone(stdout io.Writer, o hookinstall.Options) {
	if o.Link != "" {
		fmt.Fprintf(stdout, "\nLinked the CodeEval plugin for Legato: %s -> %s. It follows that release.\n", o.Root, o.Link)
	} else {
		fmt.Fprintf(stdout, "\nWrote the CodeEval plugin for Legato in %s. Install again after upgrading codeeval: files do not follow it (a link to an installed release's legato-plugin folder would).\n", o.Root)
	}
	fmt.Fprintf(stdout, "- Its action requires %s (requires.paths) and git; Legato runs it in a sandbox (bubblewrap) with no network.\n", o.Requires)
	fmt.Fprintln(stdout, "- Each agent's view gets a CodeEval button; nothing runs until you press Run there. Turn it off in Settings > Agents > Plugins, or remove it with `codeeval plugin uninstall --tool legato`.")
	if name := filepath.Base(o.Root); name != "codeeval" {
		fmt.Fprintf(stdout, "- Legato names a plugin after its folder: link this folder in as codeeval (it is %s here).\n", name)
	}
}
