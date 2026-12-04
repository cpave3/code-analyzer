package csharp

import (
	"fmt"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// linqPredicates are the LINQ methods that take a predicate.
var linqPredicates = map[string]bool{"Where": true, "Any": true, "All": true, "Count": true, "LongCount": true,
	"First": true, "FirstOrDefault": true, "Single": true, "SingleOrDefault": true, "Last": true, "LastOrDefault": true,
	"TakeWhile": true, "SkipWhile": true}

// linqAdvice is what to do when the condition is a LINQ predicate, which
// may be an expression tree that EF translates to SQL: there, a method
// call or local boolean inside the lambda is not translated.
func linqAdvice(f *rules.File, n *sitter.Node) string {
	lambda := rules.Ancestor(n, "lambda_expression")
	if lambda == nil || lambda.Parent() == nil || lambda.Parent().Kind() != "argument" {
		return ""
	}
	call := rules.Ancestor(lambda, "invocation_expression")
	if call == nil {
		return ""
	}
	fn := call.ChildByFieldName("function")
	if fn == nil || fn.Kind() != "member_access_expression" {
		return ""
	}
	name := fn.ChildByFieldName("name")
	if name == nil || !linqPredicates[f.Text(name)] {
		return ""
	}
	return fmt.Sprintf("It is the predicate of `.%s(...)`: on an EF `IQueryable`, a method or local boolean inside the lambda is not translated to SQL, "+
		"so give the groups names as query steps: chained `.Where(...)` calls for the parts of a top-level `&&`, each a named `Expression<Func<T, bool>>` or an `IQueryable<T>` extension method named for the rule it checks", f.Text(name))
}
