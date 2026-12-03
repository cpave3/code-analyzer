package main

import (
	"flag"
	"fmt"
	"io"

	"github.com/cameron/code-evaluator/internal/hookinstall"
)

var legatoPluginTarget = hookTarget{
	options: legatoOptions(legatoPlaces{hookinstall.LegatoPluginDir, hookinstall.LegatoPluginInstall}),
	done: legatoDone{"plugin", "legato-plugin", []string{
		"Its action requires {requires} (requires.paths) and git; Legato runs it in a sandbox (bubblewrap) with no network.",
		"Each agent's view gets a CodeEval button; nothing runs until you press Run there. Turn it off in Settings > Agents > Plugins, or remove it with `codeeval plugin uninstall --tool legato`.",
	}}.print,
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
	changes, err := run(*tool, o)
	if err != nil {
		return fail(stderr, err)
	}
	legatoPluginTarget.report(stdout, action == "install", o, changes)
	return 0
}
