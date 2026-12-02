The judgement detectors in Rust: a Cargo package `shop`, one module per detector.
- positive: `thin::trimmed` (thin wrapper), `tuple::extras` (unrelated tuple; also a thin wrapper:
  one caller, two statements), the loop in `checks::problems` (literal-check loop), `price::price` cut
  flat into `shipping` and `discounts` (flat split), `report::csv_row` and `csv_escape` (change island;
  `csv_escape` is also a thin wrapper), `spec::rated` (unused parameter `verbose`, constant arguments
  `3` and `false`), `shape::Area` (single implementation), `label::order_label` edited while its copy
  `user_label` is not (divergent clone), `legacy::old_total` reformatted far from the change
  (unrelated churn).
- near-miss: code that resembles each and must not be reported; the doc comments say why.
Not built by the suite (`_nocompile.txt`): it does not run cargo.
- copy: `admin::admin_label` is a structural copy of `label::user_label` (a duplication factor introduced).
