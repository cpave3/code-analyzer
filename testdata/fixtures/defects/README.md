Defect rules (`codeeval defects`, rules/v1) in Go and TypeScript in one repository.
Not built by the Go test runner (`_nocompile.txt`): the bad variant does not compile by design, and the
fixtures have no go.sum or node_modules.
- base: clean code with idioms the rules must not flag (renamed package import, hoisted function after
  return, JSX with a default React import, closures, a used private method, an err branch that returns
  the error, an allowed import inside the lib allow-list).
- bad: one instance of every rule in each language (see the per-file comments). Every rule × language
  pair must report at least one finding, and the change must fail the default gate.
- clean: the same features as bad, written without the defects. No gate finding is introduced.
codeeval.json: store must not depend on api (forbid), web/src/lib may depend only on web/src/shared (allow-list),
svc/Domain (C#) must not depend on svc/Api (forbid).
C#: base is clean (using var, attributed test, awaited ThrowsAsync); bad fires every rule implemented for C#
(unused variable, unreachable, unused private method, empty catch, catch returning null, tautological
Assert.Equal, un-awaited Assert.ThrowsAsync, Domain -> Api dependency: Order calls OrdersController.Notify;
a bare unused `using Shop.Api;` would not count, since an unused using is not a dependency).
Rules after SonarSource: bad adds, per language, commented-out code, a redundant boolean, identical branches, an
immediately returned local, a catch that only rethrows (TS, C#), a log-and-rethrow handler and an empty class (TS, C#);
Kotlin and Rust have theirs in their own scenarios' Slop files.
Guardrails: base has a `.golangci.yml` that only enables linters and a strict `web/tsconfig.json`; bad adds
`//nolint:unused`, `eslint-disable-next-line no-console`, `#pragma warning disable CS0219`, a disabled
errcheck in `.golangci.yml` (and dupl, under a `codeeval-ignore` comment), `strictNullChecks: false` and an
ESLint `no-console: off`. All advisory: they never fail the gate.
Config keys: codeeval.json declares `.env.example` complete. base reads TRIM_SUFFIX (declared); bad also reads
TRIM_PREFIX (Go), TITLE_LOCALE (TypeScript) and AUDIT_TOPIC (C#), which it does not declare. TITLE_SUFFIX is
declared by a commented-out assignment, so its read is not reported.
Kotlin: base has one clean Kotlin file (`kt/`), unchanged in bad and clean, so every language is
checked here; Kotlin's defects are covered by the `kotlin` scenario.
`bad/deploy/app.env` exists only in bad: with it as the declaration file, the change cannot be compared
for config/undeclared-key (unavailable in the base).
