# query-string notes

- **Older key.** This key was built before the current builder process. The header of `key/ANSWER-KEY.md` describes the original repros (print PASS or FAIL). It is kept as it was.
- **Ported repros.** The original repros already took the tree root and exited 1 on failure and 0 on success. The port only wraps the import of `<root>/index.js` so that a load error exits 2, and prints `BUG: ...` and `OK: ...` instead of FAIL and PASS. The assertions are not changed.
- **Setup.** The repros need only the 3 runtime dependencies, so the setup installs with `--omit=dev`. The repo has no lockfile (`.npmrc` sets `package-lock=false`), so the setup pins the resolution time with `--before`.
