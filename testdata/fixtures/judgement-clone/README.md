Divergent clone edits: an edit to one copy of a structural clone group that leaves the other copies.
Base: pairs of structural copies in Go (`price/`) and TypeScript (`src/price.ts`), and one group of
three (`labelShop`, `labelPost`, `labelGift`).
- positive: `retailTotal` (Go and TypeScript) and `labelShop` are edited, their copies are not. Three
  items; the duplication debt the change removes is all diverged copies, and the report says so.
- near-miss: both copies edited the same way (`retailTotal`/`wholesaleTotal` in Go, `packHome`/
  `packAbroad` in TypeScript), an edit of names and literals only (`stockOut`, TypeScript
  `retailTotal`), a rename (`packAbroad` to `packFar`), a merge (`taxAbroad` deleted), a
  formatting-only touch (`weighHome`) and a move to another file (`noteAbroad`). None is reported.
  `roundAbroad` is edited under a `codeeval-ignore judgement/divergent-clone` comment: accepted, and
  still counted in the diverged-copies note.
The TypeScript files are read, not built.
