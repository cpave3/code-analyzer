package all

import (
	"testing"

	"github.com/cameron/code-evaluator/internal/languages"
)

// The initial rule set must be implemented for every supported language.
// A later rule may cover a subset; it then needs an entry here with the
// reason, so a gap is a decision and not an accident.
var knownGaps = map[string]map[string]string{
	"dead-code/unused-import":            {"csharp": "a using imports a namespace; whether any of its types is used needs type resolution"},
	"dead-code/unused-export":            {"csharp": "public C# members are largely consumed through DI, reflection and framework conventions; name-based results would be mostly noise"},
	"dependencies/unresolved-import":     {"csharp": "external namespaces cannot be told from missing ones without .csproj PackageReference and package metadata"},
	"dependencies/undeclared-dependency": {"csharp": "needs .csproj PackageReference and a namespace-to-package mapping"},
	"dependencies/unused-dependency":     {"csharp": "needs .csproj PackageReference and a namespace-to-package mapping"},
	"defensive/needless-check":           {"csharp": "C# nullability is mostly declared (nullable reference types) and checked by the compiler; a syntactic version would duplicate its warnings"},
	"readability/nested-ternary":         {"go": "Go has no ternary operator", "kotlin": "Kotlin has no ternary operator: a conditional value is an if or when expression, whose branches are blocks on lines of their own", "rust": "Rust has no ternary operator: a conditional value is an if or match expression, whose branches are blocks on lines of their own"},
	"defensive/useless-catch":            {"go": noExceptions, "rust": noExceptions},
	"incomplete/empty-class":             {"go": emptyStruct, "rust": emptyStruct},
	"guardrails/relaxed-analysis-config": {"csharp": "C# analysis settings live in .editorconfig severities and MSBuild properties (NoWarn, Nullable, TreatWarningsAsErrors) across imported .props files; normalising them needs MSBuild evaluation"},
}

// noExceptions: Go and Rust return errors as values; returning one
// unchanged is how it propagates, not a redundant handler.
const noExceptions = "the language has no exceptions: an error is a returned value, and returning it unchanged is how it propagates"

// emptyStruct: Go and Rust have no classes, and an empty struct is how a
// marker, a set's value or a receiver is written.
const emptyStruct = "the language has no classes; an empty struct is idiomatic (a set's value, a method receiver, a unit marker type)"

func TestEveryRuleImplementedForEveryLanguage(t *testing.T) {
	langs := languages.Default()
	reg := Default(langs)
	if len(reg.Rules()) == 0 {
		t.Fatal("no rules")
	}
	for _, rule := range reg.Rules() {
		for _, ad := range langs.Adapters() {
			if _, ok := reg.Impl(rule.ID, ad.ID()); !ok && knownGaps[rule.ID][ad.ID()] == "" {
				t.Errorf("%s has no %s implementation", rule.ID, ad.ID())
			}
		}
	}
}
