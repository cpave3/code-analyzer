package tally

import "slices"

// What became of a raised item.
const (
	Fixed      = "fixed"
	Kept       = "kept"
	Suppressed = "suppressed"
	// NotRechecked: it went away while no later run of the session that
	// kept the base evaluated its check over its file.
	NotRechecked = "not rechecked"
)

// Outcome is what became of one item a session's runs raised.
type Outcome struct {
	Session string
	Item    Item
	Outcome string
}

// Outcomes works out, for each session, what became of each item its runs
// raised, from the runs after the last that raised it. An item is kept when
// the session's last run still raises it, or when it went away as the base
// moved on (a hook moves its base at a stop that passes, so the item was in
// a commit a check passed with); suppressed when a later run lists it among
// suppressed findings or accepted judgement items; fixed when a later run
// with the same base evaluated its check over its file, with the same
// configuration, and did not raise it; not rechecked when no later run did
// (another tier, scope or configuration).
//
// Sessions are in the order they first appear, items in the order they
// were first raised.
func Outcomes(runs []Run) []Outcome {
	var sessions []string
	bySession := map[string][]Run{}
	for _, r := range runs {
		if _, ok := bySession[r.Session]; !ok {
			sessions = append(sessions, r.Session)
		}
		bySession[r.Session] = append(bySession[r.Session], r)
	}
	var out []Outcome
	for _, s := range sessions {
		out = append(out, sessionOutcomes(s, bySession[s])...)
	}
	return out
}

func sessionOutcomes(session string, runs []Run) []Outcome {
	type key struct{ check, key string }
	var order []Item
	last := map[key]int{}
	for i, r := range runs {
		for _, it := range r.Raised {
			k := key{it.Check, it.Key}
			if _, ok := last[k]; !ok {
				order = append(order, it)
			}
			last[k] = i
		}
	}
	out := make([]Outcome, 0, len(order))
	for _, it := range order {
		k, at := key{it.Check, it.Key}, last[key{it.Check, it.Key}]
		o := Kept
		switch {
		case at == len(runs)-1:
		case slices.ContainsFunc(runs[at+1:], func(r Run) bool {
			return slices.ContainsFunc(r.Suppressed, func(s Item) bool { return key{s.Check, s.Key} == k })
		}):
			o = Suppressed
		default:
			o = after(it, runs[at], runs[at+1:])
		}
		out = append(out, Outcome{Session: session, Item: it, Outcome: o})
	}
	return out
}

// after is what became of an item last raised in run r that the later runs
// did not raise: kept when the base moved on before a run rechecked it,
// fixed when one with r's base did, else not rechecked.
func after(it Item, r Run, later []Run) string {
	for _, n := range later {
		if n.Base != r.Base {
			return Kept
		}
		if n.rechecks(it, r) {
			return Fixed
		}
	}
	return NotRechecked
}
