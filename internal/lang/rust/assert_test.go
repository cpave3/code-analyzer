package rust

import "github.com/cameron/code-evaluator/internal/lang"

var (
	_ lang.Adapter      = (*Adapter)(nil)
	_ lang.SyntaxParser = (*Adapter)(nil)
)
