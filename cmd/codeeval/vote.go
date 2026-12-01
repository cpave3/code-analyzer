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

const voteUsage = `usage: codeeval vote [--repo PATH] [--config FILE] [--no-repo-config] [--config-rev REV] <check> up|down --reason "text" [--finding REF]
       codeeval vote --enabled [--repo PATH] [config flags]   (exit 0 when the tally is on, 1 when off)`

const tallyOff = "codeeval vote: the tally is off for this repository, so nothing was recorded. Turn it on with \"tally\": {\"enabled\": true} in .codeeval.json (read from HEAD here; the hooks read it from the default branch) or in a --config file."

// voteCmd records whether a check was useful, in the tally a person reads
// (codeeval votes). It writes <common git dir>/codeeval/votes.jsonl and
// changes nothing any check does.
func voteCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("vote", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var k conn
	fs.StringVar(&k.repo, "repo", ".", "repository whose tally the vote goes in")
	k.configFlags(fs)
	reason := fs.String("reason", "", "why (required; at most 500 bytes are kept)")
	finding := fs.String("finding", "", "what the vote is about: a judgement item id (j-1a2b3c4d), file:line ...")
	enabled := fs.Bool("enabled", false, "only say whether the tally is on: exit 0 when it is, 1 when not (the hooks ask before mentioning voting)")
	pos, ok := parseInterspersed(fs, args)
	if !ok {
		return 2
	}
	if *enabled {
		return tallyEnabled(&k, pos, stderr)
	}
	if len(pos) != 2 || pos[1] != tally.Up && pos[1] != tally.Down || strings.TrimSpace(*reason) == "" {
		fmt.Fprintln(stderr, voteUsage)
		return 2
	}
	if err := config.KnownCheck(pos[0], checks()); err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 2
	}
	cfg, err := k.tallyConfig()
	if err != nil {
		return fail(stderr, err)
	}
	if !cfg.Tally.Enabled {
		fmt.Fprintln(stderr, tallyOff)
		return 1
	}
	dir, err := tally.Dir(k.repo)
	if err != nil {
		return fail(stderr, err)
	}
	v := tally.Vote{Check: pos[0], Vote: pos[1], Reason: *reason, Finding: *finding, Commit: headCommit(k.repo),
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

// tallyEnabled answers vote --enabled: exit 0 when the tally is on, 1 when
// off, 4 when the repository's configuration is not valid.
func tallyEnabled(k *conn, pos []string, stderr io.Writer) int {
	if len(pos) > 0 {
		fmt.Fprintln(stderr, voteUsage)
		return 2
	}
	cfg, err := k.tallyConfig()
	if err != nil {
		return fail(stderr, err)
	}
	if cfg.Tally.Enabled {
		return 0
	}
	return 1
}

// tallyConfig is the configuration vote and votes go by: .codeeval.json at
// HEAD (or --config-rev), then --config; outside a repository with commits,
// the defaults and --config.
func (k *conn) tallyConfig() (*config.Config, error) {
	if k.configRev == "" && !hasRevision(k.repo, "HEAD") {
		k.noRepoConfig = true
	}
	return k.loadConfig("HEAD")
}
