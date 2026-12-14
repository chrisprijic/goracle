# node-cron notes

- **Slow repro.** `key/repro/N4.mjs` takes about 9.5 seconds on the snapshot and on the parent of its fix (0.4 seconds on the fix). The scorer's limit is 20 seconds. In one verify run, with other verifies and package installs in parallel, it went over the limit on the fix parent (result `T`) and the class failed. Alone, it passes. Do not run the node-cron key under heavy parallel load.
