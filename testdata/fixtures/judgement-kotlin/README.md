The judgement detectors in Kotlin: one file per detector, read, not built (`_nocompile.txt`).
- positive: `trimmed` and `Store.key` (thin wrapper; `key` is called without `this.`), `extras` and `tail`
  (unrelated tuple, as a Pair and as `a to b`), the loop in `problems` over function references (literal-check
  loop), `price` cut into `shipping` (flat split), `label` (constant argument), `pad` (unused option), `sum`
  (unused parameter, also a thin wrapper), `Shape` (single implementation) and `writeCsv`/`csvRow` (a change
  island in a new file).
- near-miss: code that resembles each and must not be reported; the comments say why.
