package typescript

import "github.com/cameron/code-evaluator/internal/rules"

// syntax names the statement and branch kinds the shared readability checks
// read.
var syntax = &rules.Syntax{If: "if_statement", Return: "return_statement", Throw: "throw_statement", Ternary: "ternary_expression",
	Blocks: map[string]bool{"statement_block": true}, Symbol: symbol, Coerce: "Boolean(%s)"}
