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
	if row, ok := s.Latest(strings.TrimSpace(id)); ok {
		return row
	}
	return "none"
}

// Restart is the row to restart from, upper case.
func Restart(s *Store, id string) string {
	row, ok := s.Latest(strings.TrimSpace(id))
	if !ok {
		return "NONE"
	}
	return strings.ToUpper(row)
}
