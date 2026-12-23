package combined

import (
	"fmt"
	"io"

	"github.com/cameron/code-evaluator/internal/report"
)

// Reasons an analysis was skipped.
const (
	TooLarge = "too-large" // the change is past the configured limits
	Memory   = "memory"    // the analysis reached its memory budget
	NoEdits  = "no-edits"  // the transcript shows no edit in scope
)

// Skip says why nothing was analysed. A skipped report neither passed nor
// failed: it has no debt, defects or files.
type Skip struct {
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

func (s *Skip) Error() string { return s.Message }

// Skipped is the report of a change that was not analysed.
func Skipped(repository string, why *Skip) *Report {
	return &Report{Schema: Schema, Tool: report.Tool{Name: "codeeval", Version: report.ToolVersion}, Repository: repository, Mode: "change",
		Scope: []string{}, Files: []FileRow{}, Reasons: []string{}, Notes: []string{}, Skipped: why}
}

func (s *Skip) markdown(w io.Writer, repository string) {
	fmt.Fprintf(w, "# Analysis — %s\n\n**SKIPPED: %s**\n\nNothing was analysed, so this is neither a pass nor a failure.\n", repository, s.Message)
}
