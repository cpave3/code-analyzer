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
| careless | everything after the loop moved to `finish`, which takes eight parameters | +8 (excess −8, parameters (8 − 4)² = 16) |
| split6 | shipping and the total moved to `shippingTotal`, six parameters | −4 (parameters 4) |
| split5 | the same split, passing the discounted subtotal: `withShipping`, five parameters | −7 (parameters 1) |

In every split the hotspot's excess of 8 goes; the helper's parameter debt,
(parameters − 4)², decides the result. `narrow` is the 4-parameter case.

Under `--fail-on structure` (the hooks' default), the same fixture states
what blocks, what is a question and what is neither:

| Variant | Change | Expected |
|---|---|---|
| denest | the member discount's nested if/else moved to `memberDiscount`: `Total` 23 → 20, `memberDiscount` 2 (sum 23 → 22) | passes; no flat-split and no moved-code item |
| narrow | (above) a flat split, `shippingFor` with 4 parameters (sum 23 → 23) | passes; one flat-split item, no cue |
| careless | (above) a flat split through `finish`, 8 parameters | passes; flat-split item with "needs 8 of its caller's values"; parameter debt in "Do this first" |
| grow | a nested rule added inside `Total` | fails (a) |
| new31 | a new `Rate` at cognitive complexity 31 | fails (b) |
| new20 | a new `Rate` at cognitive complexity 20 | passes, with "Simplify" guidance |
| clone | `unitCount`, a third copy of `itemsTotal` | fails (c) |
| rename, move, format, padding | (above) | pass, and raise nothing |
