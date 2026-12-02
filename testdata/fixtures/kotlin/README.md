Kotlin in a two-module Gradle build (`core`, and `app` which depends on it through `project(":core")`).
Sources are read, not built (`_nocompile.txt`).
- base: clean code the rules must not flag (an elvis default, a non-null local after `?: return`, imports
  used only in a type or a template).
- bad: one instance of every rule implemented for Kotlin: `app/.../service/Slop.kt` (unused import and
  variable, unreachable statement, private and internal functions nothing calls, empty catch, catch returning
  null, catch that only logs, `TODO()` stub, `@Suppress` with a reason, a null check of a non-null parameter, a
  comment restating its statement, a "for now" comment, an undeclared `SHOP_REGION`, an import of a class
  `shop.domain` does not declare); `DiscountTest.kt` (a tautological `assertEquals(order, order)`, an
  assertion inside `thread { }`); `detekt.yml` (LongMethod `active: false`); `.editorconfig` (a ktlint rule
  disabled); and `OrderService` importing `shop.api`, which `codeeval.json` forbids (it also makes a cycle
  between service and api).
- clean: the same features without the defects.
- reuse-bad: `blog` re-implements `text.slugify` as a private copy → structural clone; reuse-good calls it.
- cycle: `shop.domain` and `shop.text` (both in core) import each other → directory cycle.
- nest-bad: `discountRate` gains nested conditionals → an existing function becomes a hotspot.
