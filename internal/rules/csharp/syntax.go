package csharp

import "github.com/cameron/code-evaluator/internal/rules"

// syntax names the statement and branch kinds the shared readability checks
// read.
var syntax = &rules.Syntax{If: "if_statement", Return: "return_statement", Throw: "throw_statement", Ternary: "conditional_expression",
	Blocks: map[string]bool{"block": true}, Symbol: symbol}
