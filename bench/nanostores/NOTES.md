# nanostores notes

- **Older key.** This key was built before the current builder process. The header of `key/ANSWER-KEY.md` describes the original repro convention (prints PASS or FAIL, always exits 0). It is kept as it was.
- **Ported repros.** The repros in `key/repro/` were ported to the current convention: `node --expose-gc N<n>.mjs <root>`. They exit 1 and print `BUG: ...` when a check fails (the failed checks are printed on stderr), exit 0 and print `OK: ...` when all checks pass, and exit 2 when `<root>/index.js` does not load. The checks are not changed.
- **Cutoff before the model cutoff.** The cutoff (v1.3.0, 2026-04-30) is before 2026-07-01. N3, N5, N6 and N7 have fixes authored before 2026-07-01 and are marked contaminated.
- **Setup.** The original snapshot used pnpm's default isolated layout, not the hoisted one. The repros need no dependencies (`tsx` is false).
