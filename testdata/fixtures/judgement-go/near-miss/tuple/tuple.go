// Package tuple reads a launch's settings.
package tuple

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// Launch is what an agent is started with.
type Launch struct {
	With map[string]string
	Off  string
}

// Start describes a launch.
func Start(l Launch, env []string) string {
	engram := strings.TrimSpace(l.With["engram"])
	on, off := partition(env, engram)
	return fmt.Sprint(engram, on, off)
}

// partition: both values come from the one loop.
func partition(env []string, engram string) (on, off []string) {
	for _, e := range env {
		if strings.HasPrefix(e, engram) {
			on = append(on, e)
		} else {
			off = append(off, e)
		}
	}
	return on, off
}

// size: both values are read from the same text.
func size(text string) (int, int, error) {
	w, err := strconv.Atoi(strings.TrimSuffix(text, "x"))
	if err != nil {
		return 0, 0, err
	}
	h, err := strconv.Atoi(strings.TrimPrefix(text, "x"))
	return w, h, err
}

// pair: one condition chooses both values, returned directly.
func pair(ok bool, a, b string) (string, int) {
	if ok {
		return strings.ToLower(a), len(strings.Fields(b))
	}
	return strings.ToUpper(a), strings.Count(b, "/")
}

// chosen: as pair, by a switch without a value.
func chosen(n int, a, b string) (string, int) {
	switch {
	case n > 3:
		return strings.ToLower(a), len(strings.Fields(b))
	default:
		return strings.ToUpper(a), strings.Count(b, "/")
	}
}

// Box is a rectangle.
type Box struct{ Left, Top, Right, Bottom int }

// extent: the values are arithmetic on one box, nothing is computed for them.
func (b Box) extent() (w, h int) {
	return b.Right - b.Left, b.Bottom - b.Top
}

// chained: the second value is computed from the first.
func chained(ctx context.Context, key string) (string, int) {
	found := lookup(ctx, key)
	return found, strings.Count(found, "/")
}

// one value and an error is not a tuple.
func one(ctx context.Context, text string) (string, error) {
	return lookup(ctx, text), ctx.Err()
}

func lookup(_ context.Context, key string) string { return strings.ToLower(key) }

// Size is a "WxH" text's parts, joined.
func Size(text string) string {
	w, h, _ := size(text)
	pair(w > h, text, "a")
	chosen(w, text, "b")
	bw, bh := Box{Right: w, Bottom: h}.extent()
	name, depth := chained(context.Background(), text)
	label, _ := one(context.Background(), name)
	return fmt.Sprint(bw, bh, label, depth)
}
