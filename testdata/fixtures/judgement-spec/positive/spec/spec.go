// Package spec renders values.
package spec

import (
	"fmt"
	"strings"
)

// Option configures a connection.
type Option func(*conn)

type conn struct {
	addr    string
	retries int
}

// Store keeps counts.
type Store interface {
	Get(k string) int
	Put(k string, v int)
}

type memStore struct{ m map[string]int }

func (s *memStore) Get(k string) int    { return s.m[k] }
func (s *memStore) Put(k string, v int) { s.m[k] = v }

// Run renders each value.
func Run(xs []int) []string {
	var out []string
	for _, x := range xs {
		out = append(out, format(x, ","), render(x, true))
	}
	out = append(out, format(len(xs), ","), render(0, false))
	c := connect("localhost")
	out = append(out, c.addr)
	var s Store = &memStore{m: map[string]int{}}
	s.Put("n", len(xs))
	return out
}

func format(v int, sep string) string { return fmt.Sprint(v) + sep }

func render(v int, verbose bool) string { return strings.Repeat("*", v) }

func connect(addr string, opts ...Option) *conn {
	c := &conn{addr: addr}
	for _, o := range opts {
		o(c)
	}
	return c
}
