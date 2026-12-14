# markdown notes

- **Setup.** The repros need only `tsx`, so the original snapshot has only `tsx` and its dependencies in `node_modules`, installed outside the pnpm workspace. The setup does the same: it installs `tsx@4.23.15` into a `mktemp -d` directory and moves that `node_modules` into the snapshot.
