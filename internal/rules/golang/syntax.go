package golang

import "github.com/cameron/code-evaluator/internal/rules"

// syntax names the statement and branch kinds the shared readability checks
// read.
var syntax = &rules.Syntax{If: "if_statement", Return: "return_statement",
	Blocks: map[string]bool{"block": true, "statement_list": true}, Symbol: funcName}
