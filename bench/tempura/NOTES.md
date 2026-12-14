# tempura notes

- **Setup.** The repo has no lockfile, so the setup installs with `npm install --no-save --no-package-lock --before=2026-11-14T00:50:46Z tsx@4.23.15`. The rebuilt `node_modules` has the same packages and versions as the original snapshot, plus the optional `fsevents`.
- **package.json.** In the original snapshot, `package.json` had been rewritten (normalized `repository` and `author`, and added `bin`, `directories`, `"type": "commonjs"`, `bugs` and `homepage`). The setup does not reproduce this. It has no effect on the key: the repros copy `<root>/src` into a scratch directory with its own `package.json`.
- **Not included.** The builder's `KEY/gen-repros.mjs.txt` (the generator of the repro files) is not included.
