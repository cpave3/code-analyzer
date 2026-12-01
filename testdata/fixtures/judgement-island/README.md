Unintegrated change islands: new production code that only other new code refers to.
Base: a Go report package used by `cmd/app`, and a TypeScript package whose entry is `src/index.ts`
(package.json `main: src/index.js`).
- positive: four islands. `writeCSV`/`csvRow` (a new file), `summary`/`totalLine` (new functions in an
  existing file), `JSONOptions`/`ToJSON` and its method (exported under `internal/`, used only by a
  test), and TypeScript `toCsv`/`row` (exported from a file nothing imports). `toXML`/`xmlEscape` are a
  fifth, accepted by a `codeeval-ignore judgement/change-island` comment on one member.
- near-miss: new code wired in by a call added to existing code (`footer`, `count`, `newStyle`,
  `style`; `trimAll`, `squash`), entry points and library surface (`main` of a new command, exported
  `fmtx.Title` outside `internal/`, `farewell` in the package entry, a default export, a route file's
  `GET`, a `vite.config.ts`), a new method of an existing type (`Row.String`), a lone unused function
  (`orphan`, the dead-code rules' case), and `format`/`formatCell`, hidden because an older variable is
  also named `format`.
The TypeScript files are read, not built.
