package main

import (
	"bytes"
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/cameron/code-evaluator/internal/clones"
	"github.com/cameron/code-evaluator/internal/combined"
	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/engine"
	"github.com/cameron/code-evaluator/internal/lang"
	"github.com/cameron/code-evaluator/internal/languages"
	"github.com/cameron/code-evaluator/internal/memo"
	"github.com/cameron/code-evaluator/internal/rules"
	"github.com/cameron/code-evaluator/internal/rules/all"
	"github.com/cameron/code-evaluator/internal/scorev2"
	"github.com/cameron/code-evaluator/internal/tally"
)

// analyzeCmd runs v2 debt, defect rules and near-duplication together.
func analyzeCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("analyze", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var c common
	c.register(fs)
	rev := fs.String("rev", "", "revision to analyse (snapshot mode)")
	base := fs.String("base", "", "base revision (change mode)")
	target := fs.String("target", "", "target revision (change mode)")
	var worktree = new(bool)
	c.worktreeFlags(fs, worktree, "change mode: working-tree changes against base")
	debtFail := fs.String("debt-fail-on", "none", "change mode: exit 3 when the v2 check fails: new-debt, net-debt, gates, structure, none")
	budget := fs.Float64("debt-budget", 0, "change mode: "+debtBudgetUsage)
	defFail := fs.String("defects-fail-on", "", "exit 3 on defects: gate, any, none (default: gate in change mode, none in snapshot mode)")
	files := fs.Int("files", 25, "rows in the per-file table (0 = all)")
	top := fs.Int("top", 50, "debt factors and defect findings listed per section (0 = all)")
	actions := fs.Int("actions", scorev2.DefaultActions, "change mode: "+actionsUsage)
	detailed := fs.Int("detailed", 5, "debt factors with full remediation text (snapshot mode)")
	session := fs.String("tally", "", "change mode, all or quick: when the configuration turns the tally on (\"tally\": {\"enabled\": true}), record what this run raised, for SESSION, in <git common dir>/codeeval/raised.jsonl (the hooks pass their session id; read by `codeeval votes`, never by a check); off, nothing is written")
	edits := fs.String("transcript", "", "change mode: only the files this Claude Code transcript (JSON lines) shows the session or its subagents editing, for an agent in a checkout others work in too; files changed by shell commands are not known")
	checks := fs.String("checks", "all", "change mode: all; quick (v2 debt and single-file defect rules on the changed files; for agent hooks); broad (cross-file defect rules and near-duplication; never fails on debt)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	change, ok := modeArgs(fs, *rev, *base, *target, *worktree)
	if !ok {
		fmt.Fprintln(stderr, "analyze needs --rev R, or --base B with exactly one of --target T or --working-tree")
		return 2
	}
	if msg := analyzeDebtArgs(*debtFail, *budget, change); msg != "" {
		fmt.Fprintln(stderr, msg)
		return 2
	}
	if !defectsFailOn(defFail, change, "--defects-fail-on", stderr) {
		return 2
	}
	if *edits != "" && !change {
		fmt.Fprintln(stderr, "--transcript applies to change mode only")
		return 2
	}
	if msg := analyzeChecksArgs(*checks, *session, change); msg != "" {
		fmt.Fprintln(stderr, msg)
		return 2
	}
	if *checks == "broad" {
		*debtFail = "none" // debt is the quick check's job
	}
	ev, cfg, code := c.open(stderr, cmp.Or(*rev, *base))
	if ev == nil {
		return code
	}
	defer ev.Close()
	limit, _ := memoryBudget() // checked by run
	stop := watchMemory(limit, func(why *combined.Skip) int { return c.skipped(why, stdout, stderr) })
	defer stop()
	if *edits != "" {
		if err := c.editedOnly(*edits, ev.RepoPath()); err != nil {
			return fail(stderr, err)
		}
		if len(c.paths) == 0 {
			stop()
			return c.skipped(&combined.Skip{Reason: combined.NoEdits, Message: "the transcript shows no edit to a file in scope"}, stdout, stderr)
		}
	}
	a := analysis{ev: ev, cfg: cfg, conn: &c.conn, langs: languages.Default(), scope: scorev2.Scope{Paths: c.paths}, defFail: *defFail, top: *top, checks: *checks, budget: *budget}
	a.reg = all.Default(a.langs)
	if *session != "" && cfg.Tally.Enabled { // off, --tally records nothing
		a.raised = &tally.Run{Session: *session, Time: time.Now().UTC().Format(time.RFC3339)}
	}
	var out *combined.Report
	var err error
	if change {
		out, err = a.change(*base, *target, *worktree, *debtFail)
	} else {
		out, err = a.snapshot(*rev)
	}
	stop() // the report is written once, by the watch or below
	var skip *combined.Skip
	if errors.As(err, &skip) {
		return c.skipped(skip, stdout, stderr)
	}
	if err != nil {
		return fail(stderr, err)
	}
	out.Defects.Repository, out.Defects.ConfigHash, out.Defects.Scope = ev.RepoName(), cfg.Hash(), c.scopeList()
	var md bytes.Buffer
	out.CapActions(*actions)
	combined.WriteMarkdown(&md, out, *files, *detailed, *top)
	code = c.emit(out, md.Bytes(), stdout, stderr)
	if code == 0 && out.Failed {
		code = 3
	}
	recordRun(c.repo, a.raised, stderr) // after the verdict, which the tally never holds up or changes
	return code
}

// analyzeChecksArgs checks --checks and --tally against the mode.
func analyzeChecksArgs(checks, session string, change bool) string {
	switch {
	case checks != "all" && checks != "quick" && checks != "broad":
		return "--checks must be all, quick or broad"
	case checks != "all" && !change:
		return "--checks quick|broad applies to change mode only"
	case session != "" && (!change || checks == "broad"):
		return "--tally applies to change mode with --checks all or quick"
	}
	return ""
}

func analyzeDebtArgs(debtFail string, budget float64, change bool) string {
	switch {
	case !checkFailOn[debtFail]:
		return "--debt-fail-on must be new-debt, net-debt, gates, structure or none"
	case budget < 0:
		return "--debt-budget must not be negative"
	case !change && debtFail != "none":
		return "--debt-fail-on applies to change mode only"
	}
	return ""
}

type analysis struct {
	ev      *engine.Evaluator
	cfg     *config.Config
	conn    *conn
	langs   *lang.Registry
	reg     *rules.Registry
	scope   scorev2.Scope
	defFail string
	top     int
	checks  string // all | quick | broad (change mode)
	budget  float64
	// raised, with --tally, receives what the change raised.
	raised *tally.Run
}

func (a analysis) opt() rules.Options { return rules.Options{InScope: a.scope.Match} }

// changeOpt returns the rule options for a change: one content cache for
// both sides (a file unchanged by the change is checked once), and for
// --checks quick only the changed files' single-file checks.
func (a analysis) changeOpt(b, t side) rules.Options {
	o := a.opt()
	o.Cache = memo.New()
	switch a.checks {
	case "quick":
		changed := changedPaths(b, t)
		o.Checks, o.Files = rules.ChecksLocal, func(p string) bool { return changed[p] && a.scope.Match(p) }
	case "broad":
		o.Checks = rules.ChecksCrossFile
	}
	return o
}

// changedPaths lists the paths whose content differs between two sides
// (added, removed or modified).
func changedPaths(b, t side) map[string]bool {
	out := map[string]bool{}
	for p, f := range t.snap.Files {
		if g := b.snap.Files[p]; g == nil || g.Blob != f.Blob {
			out[p] = true
		}
	}
	for p := range b.snap.Files {
		if t.snap.Files[p] == nil {
			out[p] = true
		}
	}
	return out
}

func (a analysis) snapshot(rev string) (*combined.Report, error) {
	s, err := snapshotOf(a.ev, rev)
	if err != nil {
		return nil, err
	}
	ex := scorev2.NewExplainReport(a.ev.RepoName(), a.cfg.Hash(), s.rev, s.snap, scorev2.Analyze(s.snap, a.cfg, scorev2.DefaultWeights()), a.scope, 0)
	d := rules.NewReport(a.reg, nil, rules.Run(a.reg, s.snap, a.cfg, a.langs, a.opt()), a.defFail)
	d.Revision, d.Config = &s.rev, a.conn.used(a.cfg, nil, nil)
	ex.Config = d.Config
	out := combined.Snapshot(ex, d)
	out.AddClones(clones.Analyze(s.snap, a.cfg, a.langs, a.scope.Match))
	if a.top > 0 && len(ex.Factors) > a.top {
		ex.Omitted += len(ex.Factors) - a.top
		ex.Factors = ex.Factors[:a.top]
	}
	d.Limit(a.top)
	return out, nil
}

func (a analysis) change(base, target string, worktree bool, debtFail string) (*combined.Report, error) {
	ch, err := changeOf(a.ev, base, target, worktree)
	if err != nil {
		return nil, err
	}
	if skip := a.overLimit(ch.set); skip != nil {
		return nil, skip
	}
	b, t := ch.b, ch.t
	ck := checkReport(a.ev, a.cfg, ch, a.scope, debtFail, a.budget)
	opt := a.changeOpt(b, t)
	d := rules.NewReport(a.reg, rules.Run(a.reg, b.snap, a.cfg, a.langs, opt), rules.Run(a.reg, t.snap, a.cfg, a.langs, opt), a.defFail)
	d.Base, d.Target, d.Config = &b.rev, &t.rev, a.conn.used(a.cfg, b.snap, t.snap)
	ck.Config = d.Config
	if r := a.raised; r != nil {
		r.Base, r.Checks, r.Scope, r.Config = b.rev.Commit, a.checks, a.scope.Paths, a.cfg.Hash()
		r.Skipped = tally.Unevaluated(config.Checks(a.reg.Checks()), ck, d)
		r.Raised, r.Suppressed = tally.Items(ck, d)
	}
	out := combined.Change(ck, d)
	out.Checks = a.checks
	if a.checks == "broad" {
		ck.Judgement = nil // the quick check's job, as debt is
	}
	if a.checks != "quick" {
		bc, tc := clones.Analyze(b.snap, a.cfg, a.langs, a.scope.Match), clones.Analyze(t.snap, a.cfg, a.langs, a.scope.Match)
		tc.NearMisses, tc.Fragments = clones.Introduced(bc.NearMisses, tc.NearMisses), clones.Introduced(bc.Fragments, tc.Fragments)
		out.AddClones(tc)
	}
	ck.Limit(a.top)
	d.Limit(a.top)
	return out, nil
}

// recordRun appends a run (with --tally; nil without) to the repository's
// tally. A failure to record is reported and does not change the outcome of
// the check.
func recordRun(repo string, r *tally.Run, stderr io.Writer) {
	if r == nil {
		return
	}
	dir, err := tally.Dir(repo)
	if err == nil {
		err = tally.AppendRun(dir, *r)
	}
	if err != nil {
		fmt.Fprintln(stderr, "codeeval: --tally: not recorded:", err)
	}
}
