# highlight notes

- **Setup.** The original snapshot added `tsx` with `pnpm add -w -D tsx --config.node-linker=hoisted --ignore-scripts`. In the rebuild environment, `pnpm add` finished its work but then did not exit. The setup therefore sets the devDependency with `npm pkg set devDependencies.tsx=4.23.15` and runs `pnpm install --no-frozen-lockfile --config.node-linker=hoisted --ignore-scripts`. The resulting `pnpm-lock.yaml` is identical to the original one, except that the `tsx` specifier is `4.23.15` (pinned) instead of `^4.23.15`.
- **Rebuild check.** The rebuilt `node_modules` has the same packages, at the same paths and versions, as the original snapshot.
