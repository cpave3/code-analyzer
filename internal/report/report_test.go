package report

import (
	"runtime/debug"
	"testing"
)

func TestDevVersion(t *testing.T) {
	rev := debug.BuildSetting{Key: "vcs.revision", Value: "b05b4b4c0ffee"}
	for _, c := range []struct {
		settings []debug.BuildSetting
		want     string
	}{
		{nil, "dev"},
		{[]debug.BuildSetting{rev}, "dev+b05b4b4"},
		{[]debug.BuildSetting{rev, {Key: "vcs.modified", Value: "false"}}, "dev+b05b4b4"},
		{[]debug.BuildSetting{rev, {Key: "vcs.modified", Value: "true"}}, "dev+b05b4b4.dirty"},
		{[]debug.BuildSetting{{Key: "vcs.revision", Value: "abc"}}, "dev"},
	} {
		if got := devVersion(c.settings); got != c.want {
			t.Errorf("devVersion(%v) = %q, want %q", c.settings, got, c.want)
		}
	}
}
