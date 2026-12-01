# repo-config: a configuration file committed in the evaluated repository

`base/.codeeval.json` tunes the checks: `lost-errors/log-and-continue` is
promoted to gate, the `dead-code` category is off but
`dead-code/unreachable-code` (a gate rule) is demoted to advisory, the
`judgement/thin-wrapper` detector is off and `debt/length` is off.

- `bad` adds code each of those settings applies to: a handler that only
  logs (gate here), an unused private function (off), a statement after
  `continue` (advisory), a thin wrapper (no question) and a function over
  80 lines (no length debt).
- `relax` is `bad` plus an edit of `.codeeval.json` that turns
  log-and-continue off, raises the hotspot threshold and excludes `gen/**`.
  The change is still judged by the base's file, and the report says so;
  `guardrails/relaxed-analysis-config` reports the new relaxations.
- `broken` commits a `.codeeval.json` with an invalid level.
