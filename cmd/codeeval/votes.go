package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/cameron/code-evaluator/internal/tally"
)

// votesCmd prints the tally of votes and outcomes per check, with the level
// changes it suggests to a person (never applied).
func votesCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("votes", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var k conn
	fs.StringVar(&k.repo, "repo", ".", "repository whose tally to read")
	k.configFlags(fs)
	format := fs.String("format", "md", "md or json")
	since := fs.String("since", "", "only votes and runs from this date (YYYY-MM-DD, UTC, or RFC 3339)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	from, err := sinceDate(*since)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if fs.NArg() > 0 || *format != "md" && *format != "json" {
		fmt.Fprintln(stderr, "usage: codeeval votes [--repo PATH] [--format md|json] [--since DATE] [--config FILE] [--no-repo-config] [--config-rev REV]")
		return 2
	}
	cfg, err := k.tallyConfig()
	if err != nil {
		return fail(stderr, err)
	}
	dir, err := tally.Dir(k.repo)
	if err != nil {
		return fail(stderr, err)
	}
	s, err := tally.Load(dir, tally.Since{At: from, Text: *since}, checks())
	if err != nil {
		return fail(stderr, err)
	}
	s.Enabled = cfg.Tally.Enabled
	var md bytes.Buffer
	tally.WriteMarkdown(&md, s)
	o := out{format: *format}
	return o.emit(s, md.Bytes(), stdout, stderr)
}

// sinceDate reads --since: a date (midnight UTC) or an RFC 3339 time.
func sinceDate(v string) (time.Time, error) {
	if v == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t, nil
	}
	t, err := time.Parse("2006-01-02", v)
	if err != nil {
		return t, fmt.Errorf("--since %q: want YYYY-MM-DD or RFC 3339", v)
	}
	return t, nil
}
