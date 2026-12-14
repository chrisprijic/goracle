# emittery notes

- **Older key.** This key was built before the current builder process. The header of `key/ANSWER-KEY.md` describes the original repro convention (`node E<n>.mjs <path to index.js>`, prints PASS or FAIL, always exits 0). It is kept as it was.
- **Ported repros.** The repros in `key/repro/` were ported to the current convention: `node --expose-gc E<n>.mjs <root>`, where `<root>` is the tree root. They exit 1 and print `BUG: ...` when the bug is present, exit 0 and print `OK: ...` when it is absent, and exit 2 when `<root>/index.js` does not load. The test bodies (including their 300 ms settle timeouts) are not changed.
- **Cutoff before the model cutoff.** The cutoff (v1.2.0, 2025-06-20) is before 2026-07-01. E1-E5 and E17 have fixes authored before 2026-07-01 and are marked contaminated.
- **Setup.** The repo has no lockfile (`.npmrc` sets `package-lock=false`), so the setup pins the resolution time with `npm install --before=2026-11-09T17:00:00Z`. The original install read an npm metadata cache that was a few days old, so this date (not the install date, 2026-11-13) reproduces its versions exactly.
- **Rebuild check.** The rebuilt `node_modules` has the same 701 packages at the same versions as the original snapshot, plus the optional `fsevents` (macOS file watching), which the original install did not have.
