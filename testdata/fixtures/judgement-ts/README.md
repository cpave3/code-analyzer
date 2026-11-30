The judgement-go cases in TypeScript: one file per detector.
- positive: `trimmed` and `Store.key` (thin wrapper), `extras` and `tail`
  (unrelated tuple, as an object and as an array), both loops in loop.ts
  (for..of and find), `shipping` (moved code).
- near-miss: code that resembles each and must not be reported; the comments say why.
Behaviour is not executed by the Go test runner (`_nocompile.txt`).
