// Command codeeval evaluates the engineering-quality delta of a Git change in
// the context of its repository. It reads the repository strictly read-only.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/cameron/code-evaluator/internal/combined"
	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/lang"
	"github.com/cameron/code-evaluator/internal/languages"
	"github.com/cameron/code-evaluator/internal/report"
)

const usage = `codeeval — repository-aware code change evaluator

Usage:
  codeeval score    --repo PATH --rev REV [flags]                 (experimental scoring/v2: absolute snapshot)
  codeeval score    --repo PATH --base REV --target REV [--steps] [flags]   (scoring/v2 delta)
  codeeval explain  --repo PATH --rev REV [--path P ...] [--top N]                     (scoring/v2 debt factors for a scope)
  codeeval check    --repo PATH --base REV (--target REV | --working-tree) [--path P ...] [--fail-on new-debt|net-debt|gates|structure|none] [--debt-budget N] [--top N]
                                                                                    (PR check: factors introduced/worsened; exit 3 on failure)
  codeeval graph    --repo PATH --rev REV --output FILE.html [--json FILE] [--max-callables N] [--config FILE]   (debt graph view)
  codeeval defects  --repo PATH (--rev REV | --base REV (--target REV | --working-tree)) [--rule ID ...] [--path P ...] [--fail-on gate|any|none] [--top N]   (defect rules, rules/v1)
  codeeval analyze  --repo PATH (--rev REV | --base REV (--target REV | --working-tree)) [--path P ...] [--debt-fail-on ...] [--debt-budget N] [--defects-fail-on ...]   (v2 debt + defects in one report)
  codeeval serve    [PATH] [--last N | --since DATE --until DATE] [--base REV] [--target REV] [--max N] [--addr 127.0.0.1:8765]   (web dashboard of the checkout's history: quality over time, graph per commit, provenance)
  codeeval hook     install|uninstall --tool claude-code [--bin PATH] [--config FILE] [--dry-run]   (add the analyze hooks to the project in the current directory)
  codeeval plugin   install|uninstall --tool legato [--dir PATH] [--bin PATH] [--copy] [--dry-run]   (a CodeEval button on each Legato agent's view: the report on its changes, on demand)
  codeeval rules    [--repo PATH] [--rev REV] [--config FILE] [--no-repo-config]   (every named check and its level; defect rules × languages)
  codeeval vote     [--repo PATH] <check> up|down --reason "text" [--finding REF]   (record whether a check was useful; writes <git common dir>/codeeval/votes.jsonl, read by no check)
  codeeval votes    [--repo PATH] [--format md|json] [--since DATE]   (per check: raised, fixed, kept, suppressed, votes; level suggestions for a person, never applied)
  codeeval attribution --repo PATH --base REV --target REV [--group-by model,harness,workflow] [--defects] [--infer-co-authors=false]   (step deltas by commit provenance)
  codeeval languages
  codeeval version

Common flags:
  --config FILE      evaluation config (JSON, configVersion 1), laid over the
                     repository's .codeeval.json; defaults otherwise
  --no-repo-config   do not read .codeeval.json, which is read through Git from
                     the evaluated revision: a change's base, never its target
  --config-rev REV   read .codeeval.json from REV instead (the hooks pass the
                     merge-base with the default branch)
  --output FILE      write the JSON report
  --summary FILE     write the Markdown summary
  --format FMT       stdout format: md (default), json, none
  --cache-dir DIR    SQLite index location (default: user cache dir/codeeval)
  --no-cache         use an in-memory index only

Additional flags for score:
  --modules N        modules shown in the Markdown summary (default 25; JSON has all)
  --top N            callables and clone groups listed (default 25; 0 = all)
  --steps            with --base/--target: add a ledger for each first-parent step

Exit codes: 0 pass, 1 error, 2 usage, 3 the check failed, 4 the repository's
.codeeval.json at the configuration revision is not valid, 5 the change is too
large to analyse (past "limits" in the configuration, or past the memory
budget: CODEEVAL_MAX_MEMORY, in MB, default 2048, 0 = none).

The evaluated repository is never modified: no checkout, reset, stash, fetch,
hooks or external diff drivers; outputs and cache may not be placed inside it.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	limit, err := memoryBudget()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if args[0] != "analyze" { // which reports it (see analyzeCmd)
		defer watchMemory(limit, func(why *combined.Skip) int {
			fmt.Fprintln(stderr, "codeeval: stopped:", why.Message)
			return exitTooLarge
		})()
	}
	switch args[0] {
	case "evaluate", "history", "analyzers":
		fmt.Fprintf(stderr, "%s was removed with scoring/v1: %s\n", args[0], removed[args[0]])
		return 2
	case "score":
		return scoreCmd(args[1:], stdout, stderr)
	case "explain":
		return explainCmd(args[1:], stdout, stderr)
	case "check":
		return checkCmd(args[1:], stdout, stderr)
	case "graph":
		return graphCmd(args[1:], stdout, stderr)
	case "defects":
		return defectsCmd(args[1:], stdout, stderr)
	case "rules":
		return rulesCmd(args[1:], stdout, stderr)
	case "analyze":
		return analyzeCmd(args[1:], stdout, stderr)
	case "hook":
		return hookCmd(args[1:], stdout, stderr)
	case "plugin":
		return pluginCmd(args[1:], stdout, stderr)
	case "serve":
		return serveCmd(args[1:], stdout, stderr)
	case "vote":
		return voteCmd(args[1:], stdout, stderr)
	case "votes":
		return votesCmd(args[1:], stdout, stderr)
	case "attribution":
		return attributionCmd(args[1:], stdout, stderr)
	case "languages":
		return listLanguages(stdout)
	case "version":
		fmt.Fprintf(stdout, "codeeval %s (%s, report %s)\n", report.ToolVersion, config.ScoringVersion, report.Schema)
		return 0
	case "-h", "--help", "help":
		fmt.Fprint(stdout, usage)
		return 0
	}
	fmt.Fprintf(stderr, "unknown command %q\n\n%s", args[0], usage)
	return 2
}

// removed names what replaces each scoring/v1 command.
var removed = map[string]string{
	"evaluate":  "use check (debt factors of a change) or analyze (debt and defects)",
	"history":   "use score --steps (a ledger per first-parent step) or attribution",
	"analyzers": "use rules (every named check and its level)",
}

func writeFile(p string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	return os.WriteFile(p, data, 0o644)
}

func listLanguages(w io.Writer) int {
	reg := languages.Default()
	fmt.Fprintln(w, "Supported languages (adapters):")
	for _, a := range reg.Adapters() {
		fmt.Fprintf(w, "  %s  %s  extensions %v\n", a.ID(), a.Version(), a.Extensions())
		caps := a.Capabilities()
		for _, c := range lang.AllCapabilities {
			if note, ok := caps[c]; ok {
				fmt.Fprintf(w, "    + %-13s %s\n", c, note)
			} else {
				fmt.Fprintf(w, "    - %-13s not supported\n", c)
			}
		}
		for _, l := range a.Limits() {
			fmt.Fprintf(w, "    ! %s\n", l)
		}
	}
	fmt.Fprintln(w, "Recognised but unsupported (counted as coverage gaps, never scored):")
	for _, d := range reg.DeclaredLanguages() {
		fmt.Fprintf(w, "  %s  extensions %v  %s\n", d.ID, d.Extensions, d.Note)
	}
	return 0
}
