Refactors that may only lower a score, one package per detector (CE-7).
- positive: one item per detector. `thin.trimmed` (thin wrapper), `tuple.extras`
  (unrelated tuple, and moved code), the loop in `loop.Problems` (literal-check loop),
  `moved.shipping` (moved code).
- near-miss: code that resembles each and must not be reported; the comments say why.
- relocated: `Price`'s branches move verbatim into `discounted` and `shipping`,
  so its debt drops and the report says the drop is relocated code.
Every variant has the same behaviour as base, apart from the near misses that
are new checks.
