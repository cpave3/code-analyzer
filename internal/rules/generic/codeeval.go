package generic

import (
	"fmt"

	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/rules"
	"github.com/cameron/code-evaluator/internal/rules/catalog"
)

// codeEvalConfig is the implementation of relaxed-analysis-config for
// CodeEval's own configuration file in the repository.
func codeEvalConfig(r *rules.Registry) rules.Impl {
	return rules.Impl{Rule: catalog.RelaxedAnalysisConfig, Language: "codeeval", Path: config.RepoFile,
		Note:  config.RepoFile + " at the repository root: checks turned off or set below their default level, thresholds moved to report less, excluded paths and accepted judgement patterns, against the built-in defaults; an invalid file, which fails every check that reads it",
		Check: func(c *rules.Context) { relaxedCodeEvalConfig(c, config.Checks(r.Checks())) }}
}

// relaxedCodeEvalConfig reports what the snapshot's .codeeval.json relaxes,
// each keyed by the setting and its value, so a change that relaxes one
// further shows it as introduced.
func relaxedCodeEvalConfig(c *rules.Context, checks []config.Check) {
	data, err := c.ReadFile(config.RepoFile)
	if err != nil {
		return // not in the snapshot: Run only calls this when it is
	}
	var cfg *config.Config
	err = fmt.Errorf("%d bytes; the limit is %d", len(data), config.MaxRepoFileBytes)
	if len(data) <= config.MaxRepoFileBytes { // checked before decoding, as when it is read
		cfg, err = config.Build(config.Layer{Origin: config.Origin{Source: config.SourceRepository, Path: config.RepoFile}, Data: data})
	}
	if err == nil {
		err = cfg.Validate(checks)
	}
	if err != nil {
		c.Report(rules.Finding{File: config.RepoFile, Line: 1, Key: "codeeval:invalid",
			Message: "CodeEval config is not valid, so every check that reads it fails: " + err.Error()})
		return
	}
	for _, x := range cfg.Relaxations(checks) {
		c.Report(rules.Finding{File: config.RepoFile, Line: config.Line(data, x.Path, x.Value), Key: "codeeval:" + x.Key, Message: "CodeEval config " + x.Message})
	}
}
