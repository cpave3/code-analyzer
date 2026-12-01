package tally

import (
	"cmp"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/report"
)

// Schema of the votes report.
const Schema = "codeeval.votes/v1"

// Suggestion thresholds.
const (
	// OffRaised: a check raised at least this often and never fixed.
	OffRaised = 10
	// OffDownSessions: down votes from at least this many sessions, and no
	// up votes.
	OffDownSessions = 3
	// PromoteRaised: an advisory-by-default rule raised at least this often
	// and fixed every time.
	PromoteRaised = 5
)

// Thresholds are the suggestion thresholds, as the report shows them.
type Thresholds struct {
	OffRaised       int `json:"offRaisedNeverFixed"`
	OffDownSessions int `json:"offDownVoteSessions"`
	PromoteRaised   int `json:"promoteRaisedAlwaysFixed"`
}

// Row is one check's tally.
type Row struct {
	Check      string `json:"check"`
	Raised     int    `json:"raised"` // items, one per session however often raised
	Fixed      int    `json:"fixed"`
	Kept       int    `json:"kept"`
	Suppressed int    `json:"suppressed"`
	// NotRechecked items went away while no later run evaluated them; the
	// suggestions leave them out.
	NotRechecked int `json:"notRechecked"`
	Up           int `json:"up"`
	Down         int `json:"down"`
	// Sessions is how many distinct sessions voted (votes without one are
	// not counted).
	Sessions int `json:"votingSessions"`
	// Reasons are the two most recent votes' reasons, newest first.
	Reasons []string `json:"recentReasons"`
}

// Suggestion is a change to .codeeval.json for a person to consider; it is
// never applied.
type Suggestion struct {
	Check  string `json:"check"`
	Rules  string `json:"rules"` // the "rules" entry to consider
	Reason string `json:"reason"`
}

// Summary is the output of `codeeval votes`.
type Summary struct {
	Schema string      `json:"schema"`
	Tool   report.Tool `json:"tool"`
	// Enabled is whether the configuration turns the tally on; off, nothing
	// new is recorded, and what the files hold is still shown.
	Enabled     bool         `json:"enabled"`
	Votes       string       `json:"votesFile"`
	Raised      string       `json:"raisedFile"`
	Since       string       `json:"since,omitempty"`
	Skipped     Skipped      `json:"skippedLines"`
	Thresholds  Thresholds   `json:"thresholds"`
	Checks      []Row        `json:"checks"`
	Suggestions []Suggestion `json:"suggestions"`
}

// Skipped counts lines that were not valid records.
type Skipped struct {
	Votes  int `json:"votes"`
	Raised int `json:"raised"`
}

// Since is a --since cutoff: the time, compared at full precision, and the
// text as given, which the report repeats. The zero value keeps everything.
type Since struct {
	At   time.Time
	Text string
}

// keeps reports whether a record made at t (RFC 3339) is from the cutoff on;
// with a cutoff, a time that does not parse is left out.
func (c Since) keeps(t string) bool {
	if c.At.IsZero() {
		return true
	}
	at, err := time.Parse(time.RFC3339, t)
	return err == nil && !at.Before(c.At)
}

// Load reads the tally in dir and summarises the records from since on,
// with the checks' default levels (see config.Checks).
func Load(dir string, since Since, checks []config.Check) (*Summary, error) {
	votes, sv, err := ReadVotes(dir)
	if err != nil {
		return nil, err
	}
	runs, sr, err := ReadRuns(dir)
	if err != nil {
		return nil, err
	}
	s := Summarize(votes, runs, since, checks)
	s.Votes, s.Raised, s.Skipped = filepath.Join(dir, VotesFile), filepath.Join(dir, RaisedFile), Skipped{sv, sr}
	return s, nil
}

// Summarize tallies votes and outcomes per check, sorted by raised (most
// first) then name, and suggests levels. The result depends only on its
// input.
func Summarize(votes []Vote, runs []Run, since Since, checks []config.Check) *Summary {
	s := &Summary{Schema: Schema, Tool: report.Tool{Name: "codeeval", Version: report.ToolVersion}, Checks: []Row{}, Suggestions: []Suggestion{},
		Thresholds: Thresholds{OffRaised, OffDownSessions, PromoteRaised}}
	s.Since = since.Text
	after := since.keeps
	rows := map[string]*Row{}
	row := func(check string) *Row {
		if rows[check] == nil {
			rows[check] = &Row{Check: check, Reasons: []string{}}
		}
		return rows[check]
	}
	for _, o := range Outcomes(slices.DeleteFunc(slices.Clone(runs), func(r Run) bool { return !after(r.Time) })) {
		r := row(o.Item.Check)
		r.Raised++
		switch o.Outcome {
		case Fixed:
			r.Fixed++
		case Kept:
			r.Kept++
		case Suppressed:
			r.Suppressed++
		case NotRechecked:
			r.NotRechecked++
		}
	}
	tallyVotes(votes, after, row)
	for _, r := range rows {
		s.Checks = append(s.Checks, *r)
	}
	slices.SortFunc(s.Checks, func(a, b Row) int { return cmp.Or(cmp.Compare(b.Raised, a.Raised), strings.Compare(a.Check, b.Check)) })
	defaults := map[string]config.Level{}
	for _, c := range checks {
		defaults[c.Name] = c.Default
	}
	for _, r := range s.Checks {
		if sg, ok := suggest(r, defaults[r.Check]); ok {
			s.Suggestions = append(s.Suggestions, sg)
		}
	}
	return s
}

// tallyVotes counts the votes cast from since on, the sessions that cast
// them and their two most recent reasons.
func tallyVotes(votes []Vote, after func(string) bool, row func(string) *Row) {
	var kept []Vote
	for _, v := range votes {
		if after(v.Time) {
			kept = append(kept, v)
		}
	}
	slices.Reverse(kept) // later lines first on a tie of times
	slices.SortStableFunc(kept, func(a, b Vote) int { return strings.Compare(b.Time, a.Time) })
	sessions := map[string]map[string]bool{}
	for _, v := range kept {
		r := row(v.Check)
		if v.Vote == Up {
			r.Up++
		} else {
			r.Down++
		}
		if v.Session != "" {
			if sessions[v.Check] == nil {
				sessions[v.Check] = map[string]bool{}
			}
			sessions[v.Check][v.Session] = true
			r.Sessions = len(sessions[v.Check])
		}
		if len(r.Reasons) < 2 {
			r.Reasons = append(r.Reasons, v.Reason)
		}
	}
}

// suggest is the level change a check's tally points to, if any. Items
// that were not rechecked count for neither.
func suggest(r Row, def config.Level) (Suggestion, bool) {
	var why []string
	decided := r.Raised - r.NotRechecked
	if decided >= OffRaised && r.Fixed == 0 {
		why = append(why, fmt.Sprintf("raised %d times and never fixed (threshold %d)", decided, OffRaised))
	}
	if r.Sessions >= OffDownSessions && r.Up == 0 && r.Down > 0 {
		why = append(why, fmt.Sprintf("down votes from %d sessions and no up votes (threshold %d)", r.Sessions, OffDownSessions))
	}
	if len(why) > 0 {
		return Suggestion{r.Check, rulesEntry(r.Check, config.Off), strings.Join(why, "; ")}, true
	}
	if def == config.Advisory && config.Category(r.Check) != config.JudgementCategory && decided >= PromoteRaised && r.Fixed == decided {
		return Suggestion{r.Check, rulesEntry(r.Check, config.Gate),
			fmt.Sprintf("advisory by default, raised %d times and fixed every time (threshold %d)", decided, PromoteRaised)}, true
	}
	return Suggestion{}, false
}

func rulesEntry(check string, lvl config.Level) string {
	return fmt.Sprintf(`"rules": {%q: %q}`, check, lvl)
}

// WriteMarkdown writes the tally for a person to read.
func WriteMarkdown(w io.Writer, s *Summary) {
	fmt.Fprintln(w, "# Check tally")
	fmt.Fprintln(w)
	since := ""
	if s.Since != "" {
		since = ", since " + s.Since
	}
	fmt.Fprintf(w, "From `%s` and `%s`%s. Votes and outcomes change nothing by themselves: they are for a person deciding on levels in `.codeeval.json`.\n\n", s.Votes, s.Raised, since)
	if !s.Enabled {
		fmt.Fprintln(w, "The tally is off for this repository: the hooks and `codeeval vote` record nothing. Turn it on with `\"tally\": {\"enabled\": true}` in .codeeval.json (the hooks read it from the default branch).")
		fmt.Fprintln(w)
	}
	if s.Skipped.Votes+s.Skipped.Raised > 0 {
		fmt.Fprintf(w, "Skipped lines that are not valid records: %d in votes, %d in raised.\n\n", s.Skipped.Votes, s.Skipped.Raised)
	}
	if len(s.Checks) == 0 {
		fmt.Fprintln(w, "Nothing recorded yet: `codeeval vote` records votes, and the hooks (`analyze --tally`) what checks raised.")
		return
	}
	fmt.Fprintln(w, "| Check | Raised | Fixed | Kept | Suppressed | Not rechecked | Up | Down | Voting sessions | Recent reasons |")
	fmt.Fprintln(w, "|---|---|---|---|---|---|---|---|---|---|")
	for _, r := range s.Checks {
		var reasons []string
		for _, x := range r.Reasons {
			reasons = append(reasons, cell(x))
		}
		fmt.Fprintf(w, "| `%s` | %d | %d | %d | %d | %d | %d | %d | %d | %s |\n", r.Check, r.Raised, r.Fixed, r.Kept, r.Suppressed, r.NotRechecked, r.Up, r.Down, r.Sessions, strings.Join(reasons, "; "))
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Raised counts items, once per session however often raised. Fixed: a later run with the same base, configuration and scope evaluated the check and did not raise it; kept: still raised by the session's last run, or committed as the base moved on; suppressed: a later run suppressed or accepted it; not rechecked: gone, but no later run evaluated it (another tier, scope or configuration). Suggestions leave out items not rechecked.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "## Suggestions (never applied)")
	fmt.Fprintln(w)
	fmt.Fprintf(w, "Thresholds: off when raised at least %d times and never fixed, or down-voted from at least %d sessions with no up votes; gate when advisory by default and raised at least %d times, fixed every time.\n\n", OffRaised, OffDownSessions, PromoteRaised)
	if len(s.Suggestions) == 0 {
		fmt.Fprintln(w, "None.")
	}
	for _, sg := range s.Suggestions {
		fmt.Fprintf(w, "- `%s`: consider `%s` in .codeeval.json: %s.\n", sg.Check, sg.Rules, sg.Reason)
	}
}

// cell makes free text safe in a Markdown table cell.
func cell(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	return strings.ReplaceAll(s, "|", `\|`)
}
