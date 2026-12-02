package kotlin

import (
	"testing"

	"github.com/cameron/code-evaluator/internal/rules/catalog"
)

func TestComments(t *testing.T) {
	files := map[string]string{
		"A.kt": `package a

/**
 * Refactored to use the new pricing. Totals an order.
 */
class Order {
    fun total(items: List<Int>): Int {
        // increment the count
        count++
        // the sum excludes refunds, which the ledger books separately
        val sum = items.sum()
        /* for now, no discounts */
        return sum
    }

    var count = 0
}
`,
	}
	check(t, catalog.RestatesCode, files,
		"advisory A.kt:8 comment \"increment the count\" restates the statement below it (`count++`): say why, or delete it")
	check(t, catalog.ChangeNarration, files,
		"advisory A.kt:3 comment narrates the change that wrote it (\"refactored\"): \"Refactored to use the new pricing. Totals an order.\". Say what the code does and why, or delete the comment",
		"advisory A.kt:12 comment defers the work (\"for now\"): \"for now, no discounts\". Say what the code does and why, or delete the comment",
	)
}
