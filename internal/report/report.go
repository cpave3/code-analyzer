// Package report holds what every report shares: the producing tool and
// the revisions a report pins.
package report

import (
	"fmt"
	"runtime/debug"
	"strings"
)

// Schema is the scoring/v1 report format, which is no longer produced;
// `codeeval version` still prints it so that line stays as it was.
const Schema = "codeeval.report/v1"

// ToolVersion is the evaluator version. A release build sets it to the
// release's version (scripts/release.sh with CODEEVAL_VERSION) through
// -ldflags "-X github.com/cameron/code-evaluator/internal/report.ToolVersion=X.Y.Z".
// Any other build is "dev", followed by the commit Go recorded it was built
// from, if any: dev+b05b4b4, or dev+b05b4b4.dirty with uncommitted changes.
var ToolVersion = "dev"

func init() {
	if ToolVersion != "dev" {
		return
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		ToolVersion = devVersion(info.Settings)
	}
}

// devVersion names a build that no release stamped by its commit.
func devVersion(settings []debug.BuildSetting) string {
	rev, dirty := "", false
	for _, s := range settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if len(rev) < 7 {
		return "dev"
	}
	v := "dev+" + rev[:7]
	if dirty {
		v += ".dirty"
	}
	return v
}

// Tool identifies the producer.
type Tool struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// Revision pins one side of an evaluation.
type Revision struct {
	Ref        string `json:"ref"`
	Commit     string `json:"commit"`
	Tree       string `json:"tree"`
	CommitTime string `json:"commitTime,omitempty"`
}

// ListMax bounds a list in Markdown; JSON has it whole.
const ListMax = 10

// List joins parts, cut after ListMax.
func List(parts []string, sep string) string {
	if len(parts) <= ListMax {
		return strings.Join(parts, sep)
	}
	return fmt.Sprintf("%s%sand %d more", strings.Join(parts[:ListMax], sep), sep, len(parts)-ListMax)
}
