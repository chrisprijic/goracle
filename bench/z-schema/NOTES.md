# z-schema notes

- **Generated metaschemas.** z-schema builds `src/schemas/*.json` from the `json-schema-spec` git submodules, which `git archive` does not include. The setup fetches each submodule at the commit that the cutoff tree pins, runs `scripts/copy-schemas.mts`, stages a copy in `node_modules/.zs-schemas/` (the repros copy any missing file from there into the tree under test), and then removes `json-schema-spec/` and `test/public/` to match the original snapshot. The staged files are identical to the original snapshot's.
- **Dropped repro.** The builder's `KEY/repro/` also had `Z25.mjs`, for a class that is not in the key. It is not included.
