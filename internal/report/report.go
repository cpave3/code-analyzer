// Package report holds what every report shares: the producing tool and
// the revisions a report pins.
package report

// Schema is the scoring/v1 report format, which is no longer produced;
// `codeeval version` still prints it so that line stays as it was.
const Schema = "codeeval.report/v1"

// ToolVersion is the evaluator version.
const ToolVersion = "0.9.3-poc"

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
