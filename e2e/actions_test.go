package e2e

import (
	"strings"
	"testing"
)

// What a blocked agent reads first: one action per item, reuse before
// deleting dead code, both before restructuring.
func TestAnalyzeListsActionsFirst(t *testing.T) {
	r := cli(t, "analyze", "--repo", repos["reuse"], "--base", "base", "--target", "bad", "--checks", "quick", "--no-cache")
	head, _, _ := strings.Cut(r.stdout, "## Summary")
	if !strings.Contains(head, "## Do this first\n\n1. Reuse: `slugTag` (tags/tags.go:23) copies `Slugify` (text/slug.go:9); call it instead of keeping the copy") {
		t.Errorf("the copy and what it copies come first:\n%s", head)
	}
	r = cli(t, "analyze", "--repo", repos["defects"], "--config", scenarios["defects"].Config, "--base", "base", "--target", "bad", "--checks", "quick", "--no-cache")
	head, _, _ = strings.Cut(r.stdout, "## Summary")
	if !strings.Contains(head, "1. Delete: ") {
		t.Errorf("dead code the change left is an action:\n%s", head)
	}
	r = cli(t, "analyze", "--repo", repos["complexity"], "--base", "base", "--target", "bad", "--checks", "quick", "--no-cache")
	head, _, _ = strings.Cut(r.stdout, "## Summary")
	if !strings.Contains(head, "1. Simplify `Discount` (pricing/pricing.go:12): cognitive complexity 17, above 15.") ||
		!strings.Contains(head, "a helper that needs many parameters adds parameter debt instead") {
		t.Errorf("a hotspot is one action, with the bar for fixing it:\n%s", head)
	}
}
