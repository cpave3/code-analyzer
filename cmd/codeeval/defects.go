package main

import (
	"bytes"
	"cmp"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/gitsrc"
	"github.com/cameron/code-evaluator/internal/languages"
	"github.com/cameron/code-evaluator/internal/memo"
	"github.com/cameron/code-evaluator/internal/rules"
	"github.com/cameron/code-evaluator/internal/rules/all"
	"github.com/cameron/code-evaluator/internal/scorev2"
)

// defectsCmd runs the defect rules on a revision or a change.
func defectsCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("defects", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var c common
	c.register(fs)
	rev := fs.String("rev", "", "revision to check (snapshot mode)")
	base := fs.String("base", "", "base revision (change mode)")
	target := fs.String("target", "", "target revision (change mode)")
	var worktree = new(bool)
	c.worktreeFlags(fs, worktree, "change mode: check working-tree changes against base")
	var only pathList
	fs.Var(&only, "rule", "rule ID or category to run (repeatable, comma-separated); default all")
	failOn := fs.String("fail-on", "", "exit 3 when: gate (gate findings; in change mode introduced ones), any, none. Default: gate in change mode, none in snapshot mode")
	top := fs.Int("top", 0, "findings listed (0 = all)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	change, ok := modeArgs(fs, *rev, *base, *target, *worktree)
	if !ok {
		fmt.Fprintln(stderr, "defects needs --rev R, or --base B with exactly one of --target T or --working-tree")
		return 2
	}
	if !defectsFailOn(failOn, change, "--fail-on", stderr) {
		return 2
	}
	ev, cfg, code := c.open(stderr, cmp.Or(*rev, *base))
	if ev == nil {
		return code
	}
	defer ev.Close()
	langs := languages.Default()
	reg := all.Default(langs)
	if !rulesKnown(reg, only, stderr) {
		return 2
	}
	opt := rules.Options{Only: only, InScope: scorev2.Scope{Paths: c.paths}.Match, Cache: memo.New()}
	var r *rules.Report
	if !change {
		s, err := snapshotOf(ev, *rev)
		if err != nil {
			return fail(stderr, err)
		}
		r = rules.NewReport(reg, nil, rules.Run(reg, s.snap, cfg, langs, opt), *failOn)
		r.Revision, r.Config = &s.rev, c.used(cfg, nil, nil)
	} else {
		b, t, err := changePair(ev, *base, *target, *worktree)
		if err != nil {
			return fail(stderr, err)
		}
		r = rules.NewReport(reg, rules.Run(reg, b.snap, cfg, langs, opt), rules.Run(reg, t.snap, cfg, langs, opt), *failOn)
		r.Base, r.Target, r.Config = &b.rev, &t.rev, c.used(cfg, b.snap, t.snap)
	}
	r.Repository, r.ConfigHash, r.Selected, r.Scope = ev.RepoName(), cfg.Hash(), only, c.scopeList()
	r.Limit(*top)
	var md bytes.Buffer
	rules.WriteMarkdown(&md, r)
	if code := c.emit(r, md.Bytes(), stdout, stderr); code != 0 {
		return code
	}
	if r.Failed {
		return 3
	}
	return 0
}

// defectsFailOn applies the mode default and validates a defects fail-on flag.
func defectsFailOn(v *string, change bool, flagName string, stderr io.Writer) bool {
	if *v == "" {
		*v = rules.FailNone
		if change {
			*v = rules.FailGate
		}
	}
	if *v != rules.FailGate && *v != rules.FailAny && *v != rules.FailNone {
		fmt.Fprintln(stderr, flagName+" must be gate, any or none")
		return false
	}
	return true
}

// rulesKnown checks --rule selections (the configuration's names are
// checked when it is loaded).
func rulesKnown(reg *rules.Registry, only []string, stderr io.Writer) bool {
	for _, id := range only {
		if !knownRule(reg, id) {
			fmt.Fprintf(stderr, "unknown rule or category %q (see `codeeval rules`)\n", id)
			return false
		}
	}
	return true
}

func knownRule(reg *rules.Registry, id string) bool {
	for _, r := range reg.Rules() {
		if r.ID == id || strings.HasPrefix(r.ID, id+"/") {
			return true
		}
	}
	return false
}

// rulesCmd lists every named check with its default and effective level,
// then the defect rules by language. The levels come from the repository's
// .codeeval.json at --rev (when --repo is a Git repository) and --config.
func rulesCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("rules", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var k conn
	fs.StringVar(&k.repo, "repo", ".", "repository whose "+config.RepoFile+" sets levels (outside a Git repository: the defaults)")
	k.configFlags(fs)
	rev := fs.String("rev", "HEAD", "revision to read "+config.RepoFile+" from")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "usage: codeeval rules [--repo PATH] [--rev REV] [--config FILE] [--no-repo-config]")
		return 2
	}
	if !repoSet(fs) && !hasRevision(k.repo, *rev) {
		k.noRepoConfig = true // not in a repository, or one without commits: nothing to read
	}
	cfg, err := k.loadConfig(*rev)
	if err != nil {
		return fail(stderr, err)
	}
	langs := languages.Default()
	var ids []string
	for _, a := range langs.Adapters() {
		ids = append(ids, a.ID())
	}
	reg := all.Default(langs)
	writeLevels(stdout, cfg, config.Checks(reg.Checks()))
	rules.WriteCatalog(stdout, reg, ids)
	return 0
}

// hasRevision reports whether path is a Git repository in which rev
// resolves to a commit.
func hasRevision(path, rev string) bool {
	repo, err := gitsrc.Open(path)
	if err != nil {
		return false
	}
	defer repo.Close()
	_, err = repo.ResolveCommit(rev)
	return err == nil
}

// writeLevels lists each check's default and effective level, and what
// set it.
func writeLevels(w io.Writer, cfg *config.Config, checks []config.Check) {
	fmt.Fprintln(w, "Checks and levels (`rules` in "+config.RepoFile+" or --config). Defect rules: off, advisory, gate; judgement/*: off, advisory; debt/*: off, on.")
	if len(cfg.Files()) == 0 {
		fmt.Fprintln(w, "Configuration: built-in defaults.")
	}
	for _, f := range cfg.Files() {
		fmt.Fprintf(w, "Configuration: %s\n", f)
	}
	fmt.Fprintln(w)
	fmt.Fprintf(w, "  %-38s %-9s %-9s %s\n", "check", "default", "level", "set by")
	for _, r := range cfg.Resolve(checks) {
		fmt.Fprintf(w, "  %-38s %-9s %-9s %s\n", r.Name, r.Default, r.Effective, r.Source)
	}
	fmt.Fprintln(w)
}
