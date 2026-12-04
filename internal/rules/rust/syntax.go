package rust

import "github.com/cameron/code-evaluator/internal/rules"

// syntax names the statement and branch kinds the shared readability checks
// read.
var syntax = &rules.Syntax{If: "if_expression", Return: "return_expression",
	Blocks: map[string]bool{"block": true}, Symbol: symbol, CompareLiterals: true, Tails: true}
