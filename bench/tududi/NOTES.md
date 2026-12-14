Repros import the backend modules in-process with NODE_ENV=test and DB_FILE=:memory:. The setup rebuilds the sqlite3 native module with node-gyp (prebuilt download is not reachable on the build VM; needs python3.11 or python3 and a C++ toolchain).
Fixes dated after the PostgreSQL-only switch (e77dc529, 2026-11-02) cannot run on SQLite and are excluded.
