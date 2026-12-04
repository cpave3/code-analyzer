// Package thin looks rows up by name.
package thin

import "strings"

// Store holds rows by name.
type Store struct{ rows map[string]string }

// Latest is a row by name.
func (s *Store) Latest(id string) (string, bool) {
	row, ok := s.rows[id]
	return row, ok
}

// Resume is the row to resume from.
func Resume(s *Store, id string) string {
	if row, ok := s.Latest(shared(id)); ok {
		return Fallback(row)
	}
	return tested("none")
}

// shared has two callers.
func shared(id string) string {
	return strings.TrimSpace(id)
}

// tested has a test of its own.
func tested(id string) string {
	return strings.ToLower(id)
}

// Fallback is exported.
func Fallback(row string) string {
	return strings.Trim(row, "-")
}

// longer has one caller, but more than a line or two of its own.
func longer(row string) string {
	row = strings.ReplaceAll(row, "_", "-")
	row = strings.TrimSuffix(row, ".row")
	row = strings.TrimPrefix(row, "row.")
	return strings.ToUpper(row)
}

// dashed is kept, with a reason.
// codeeval-ignore judgement/thin-wrapper: the domain's word for it
func dashed(row string) string {
	return strings.ReplaceAll(row, " ", "-")
}

// Restart is the row to restart from, upper case.
func Restart(s *Store, id string) string {
	row, ok := s.Latest(shared(id))
	if !ok {
		return "NONE"
	}
	return longer(dashed(row))
}

// Callers of a method value are not calls: Restarter hands one out.
func Restarter(s *Store) func(string) string { return s.restart }

func (s *Store) restart(id string) string { return Restart(s, id) }

// Stale reports a row to drop.
func Stale(row string) bool {
	return row != "" && expired(row)
}

// expired is a predicate named for the rule it checks, the shape
// readability/mixed-condition asks for: not a thin wrapper.
func expired(row string) bool {
	return strings.HasPrefix(row, "tmp.") || strings.HasSuffix(row, ".lock") && row != ".lock"
}
