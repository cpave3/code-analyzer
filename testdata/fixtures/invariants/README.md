# invariants

Each variant makes one change to the base, to test one property of the debt
model (`e2e/invariants_test.go`). The base owes 10.1: `Total` at cognitive
complexity 23 (8 over the threshold of 15) and the clone pair
`itemsTotal`/`linesTotal` (2.1).

| Variant | Change | Expected debt change |
|---|---|---|
| rename | `Total` becomes `Price` | 0 |
| move | `Total` moves to `total.go` | 0 |
| format | comments and blank lines inside `Total` | 0 |
| padding | straight-line lines in `Total`, a new straight-line `Summary` | 0 (debt per kLOC falls) |
| thin | a thin wrapper `region` (a judgement item) | reference for thin-accepted |
| thin-accepted | thin, accepted with `codeeval-ignore judgement/thin-wrapper` | 0 against thin |
| consolidate | `linesTotal` deleted, its caller uses `itemsTotal` | −2.1 |
| narrow | shipping extracted to `shippingFor(o, weight, fragile, bulky)` | −8 |
| careless | everything after the loop moved to `finish`, which takes eight parameters | should be ≥ 0; is −2 (known violation) |

`careless` breaks the invariant that threading locals through a helper does
not lower debt: `finish` sits at the threshold and `Total` falls to 8, so the
excess of 8 goes, and eight parameters cost only 2 × (8 − 5) = 6.
