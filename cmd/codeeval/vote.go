package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/gitsrc"
	"github.com/cameron/code-evaluator/internal/tally"
)

const voteUsage = `usage: codeeval vote [--repo PATH] <check> up|down --reason "text" [--finding REF]`

// voteCmd records whether a check was useful, in the tally a person reads
// (codeeval votes). It writes <common git dir>/codeeval/votes.jsonl and
// changes nothing any check does.
func voteCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("vote", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repo := fs.String("repo", ".", "repository whose tally the vote goes in")
	reason := fs.String("reason", "", "why (required; at most 500 bytes are kept)")
	finding := fs.String("finding", "", "what the vote is about: a judgement item id (j-1a2b3c4d), file:line ...")
	pos, ok := parseInterspersed(fs, args)
	if !ok {
		return 2
	}
	if len(pos) != 2 || pos[1] != tally.Up && pos[1] != tally.Down || strings.TrimSpace(*reason) == "" {
		fmt.Fprintln(stderr, voteUsage)
		return 2
	}
	if err := config.KnownCheck(pos[0], checks()); err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 2
	}
	dir, err := tally.Dir(*repo)
	if err != nil {
		return fail(stderr, err)
	}
	v := tally.Vote{Check: pos[0], Vote: pos[1], Reason: *reason, Finding: *finding, Commit: headCommit(*repo),
		Time: time.Now().UTC().Format(time.RFC3339), Session: session(), Model: os.Getenv("AGENT_MODEL"), Harness: os.Getenv("AGENT_HARNESS")}
	if err := tally.AppendVote(dir, v); err != nil {
		return fail(stderr, err)
	}
	fmt.Fprintf(stdout, "Recorded %s on %s in %s/%s. A vote changes nothing by itself; the owner reads the tally (codeeval votes).\n", pos[1], pos[0], dir, tally.VotesFile)
	return 0
}

// parseInterspersed parses flags given before, between or after the
// positional arguments, and returns those.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, bool) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, false
		}
		if fs.NArg() == 0 {
			return pos, true
		}
		pos, args = append(pos, fs.Arg(0)), fs.Args()[1:]
	}
}

// session is the agent session a vote comes from: Claude Code's session id,
// else Legato's execution id, else "".
func session() string {
	for _, k := range []string{"CLAUDE_CODE_SESSION_ID", "LEGATO_EXECUTION_ID"} {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return ""
}

// headCommit is HEAD's commit, "" in a repository without commits.
func headCommit(path string) string {
	repo, err := gitsrc.Open(path)
	if err != nil {
		return ""
	}
	defer repo.Close()
	sha, _ := repo.ResolveCommit("HEAD")
	return sha
}
