package tuple

import (
	"context"
	"testing"
)

func TestParts(t *testing.T) {
	if w, h := (Box{Right: 2, Bottom: 3}).extent(); w != 2 || h != 3 {
		t.Fatal(w, h)
	}
	if found, depth := chained(context.Background(), "A/B"); found != "a/b" || depth != 1 {
		t.Fatal(found, depth)
	}
	if got, err := one(context.Background(), "A"); got != "a" || err != nil {
		t.Fatal(got, err)
	}
}
