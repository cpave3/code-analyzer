# slop

Structural slop an agent tends to leave behind, which builds and passes its
tests (`e2e/slop_test.go`). `bad` adds each kind to a clean `base`, in Go
(`order/`) and TypeScript (`web/src/`). Every finding is advisory: none
fails a check or adds debt.

| Kind | Rule or detector | In `bad` |
|---|---|---|
| A comment narrating the edit or deferring the work | `comments/change-narration` | "Now uses a running total instead of the old ..."; "Simplified version for now" |
| A comment restating its statement | `comments/restates-code` | `// return the total` above `return total`; `// return the sum` above `return sum` |
| An error that is only logged | `lost-errors/log-and-continue` | `Save` logs a failed `os.WriteFile` and reports "saved"; `save` logs a failed upload and returns "saved " |
| A needless nil/null check | `defensive/needless-check` | `Largest` checks `best == nil` after reading `best.Qty`; `bySku` checks `!out` right after `new Map()` |
| A stub body | `incomplete/stub-body` | `Refund` returns `errors.New("refund: not implemented")`; `refund` throws `not implemented` |

Near misses that must stay silent: `// add the line total` above
`total += l.Qty * l.Cents` (`l` is not "line"), and the doc comments.
