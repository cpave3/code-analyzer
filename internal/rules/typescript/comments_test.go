package typescript

import (
	"testing"

	"github.com/cameron/code-evaluator/internal/rules/catalog"
)

func TestComments(t *testing.T) {
	src := `// eslint-disable-next-line no-console
/** Returns the new value. Used to compute totals. */
export function total(items: number[]): number {
  // Changed to reduce instead of a loop, as requested.
  let sum = 0;
  // increment the count
  count++;
  /* the input's placeholder text is set by the form */
  // In a real implementation this would read the cache.
  for (const i of items) sum += i;
  // return the sum
  return sum;
}

class Store {
  // the store's items
  items: number[] = [];
}

let count = 0;
`
	check(t, []tc{
		{"narration", catalog.ChangeNarration, map[string]string{"src/a.ts": src}, []string{
			"advisory:narrates the change that wrote it (\"changed to\")",
			"advisory:defers the work (\"in a real implementation\")",
		}},
		{"restates", catalog.RestatesCode, map[string]string{"src/a.ts": src}, []string{
			"advisory:comment \"increment the count\" restates the statement below it (`count++;`)",
			"advisory:comment \"return the sum\" restates the statement below it (`return sum;`)",
		}},
	})
}
