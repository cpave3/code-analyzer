package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"

	"github.com/cameron/code-evaluator/internal/changemap"
	"github.com/cameron/code-evaluator/internal/engine"
	"github.com/cameron/code-evaluator/internal/report"
)

// mapCmd writes the change map (base..target) or the explore map (one
// revision): map.json (codeeval.map/v1) and an offline map.html.
func mapCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("map", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var k conn
	k.register(fs)
	var worktree bool
	k.worktreeFlags(fs, &worktree, "map the working tree against --base")
	rev := fs.String("rev", "", "revision to explore")
	base := fs.String("base", "", "base revision of the change")
	target := fs.String("target", "", "target revision of the change")
	output := fs.String("output", "", "HTML output path")
	jsonOut := fs.String("json", "", "map JSON output path (codeeval.map/v1)")
	var refs pathList
	fs.Var(&refs, "refs", "also list ≈ callers of these names (repeatable, comma-separated)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	isChange, ok := modeArgs(fs, *rev, *base, *target, worktree)
	if !ok || *output == "" && *jsonOut == "" {
		fmt.Fprintln(stderr, "map needs --rev R, or --base B with --target T or --working-tree; and --output and/or --json")
		return 2
	}
	ev, _, code := k.open(stderr, *base+*rev, *output, *jsonOut)
	if ev == nil {
		return code
	}
	defer ev.Close()
	var m *changemap.Map
	var err error
	if isChange {
		m, err = changeMap(ev, *base, *target, worktree, refs)
	} else {
		m, err = exploreMap(ev, *rev)
	}
	if err != nil {
		return fail(stderr, err)
	}
	if err := writeMap(m, *output, *jsonOut); err != nil {
		return fail(stderr, err)
	}
	s := m.Stats
	if !isChange {
		fmt.Fprintf(stdout, "map: %d nodes, %d edges; first screen %d boxes, depth %d\n", s.Nodes, s.Edges, s.FirstScreen, s.MaxDepth)
		return 0
	}
	fmt.Fprintf(stdout, "map: %d files, %d hunks → %d clusters + %d folds (%d hunks folded), uncharted %d, impure fold hunks %d; first screen %d boxes, depth %d\n",
		s.Files, s.Hunks, s.Clusters, s.Folds, s.FoldedHunks, s.Uncharted, s.ImpureFoldHunks, s.FirstScreen, s.MaxDepth)
	return 0
}

func changeMap(ev *engine.Evaluator, base, target string, worktree bool, refs []string) (*changemap.Map, error) {
	b, t, err := changePair(ev, base, target, worktree)
	if err != nil {
		return nil, err
	}
	cs, err := ev.ChangeSet(b.snap, t.snap)
	if err != nil {
		return nil, err
	}
	return changemap.BuildChange(changemap.Input{
		Repository: ev.RepoName(), Tool: "codeeval " + report.ToolVersion,
		Base: changemap.Rev{Ref: base, Commit: b.rev.Commit}, Target: changemap.Rev{Ref: t.rev.Ref, Commit: t.rev.Commit},
		BaseSnap: b.snap, TargetSnap: t.snap, Change: cs, Refs: refs, Wiring: ev.Config().Map.Wiring,
	})
}

func exploreMap(ev *engine.Evaluator, rev string) (*changemap.Map, error) {
	s, err := snapshotOf(ev, rev)
	if err != nil {
		return nil, err
	}
	return changemap.BuildExplore(ev.RepoName(), "codeeval "+report.ToolVersion, changemap.Rev{Ref: rev, Commit: s.rev.Commit}, s.snap, ev.Config().Map.Wiring), nil
}

func writeMap(m *changemap.Map, htmlPath, jsonPath string) error {
	if jsonPath != "" {
		js, err := json.MarshalIndent(m, "", " ")
		if err != nil {
			return err
		}
		if err := writeFile(jsonPath, append(js, '\n')); err != nil {
			return err
		}
	}
	if htmlPath == "" {
		return nil
	}
	var page bytes.Buffer
	if err := changemap.WriteHTML(&page, m); err != nil {
		return err
	}
	return writeFile(htmlPath, page.Bytes())
}
