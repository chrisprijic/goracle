#!/bin/sh
# Records the scenarios on upstream TanStack Oracles at COMMIT, taken from
# CHECKOUT or else cloned, and reports how the recording differs from
# recorded.json. README.md, "Record", describes it.
set -eu
if [ $# -lt 1 ] || [ $# -gt 2 ]; then
	echo "usage: $0 COMMIT [CHECKOUT]" >&2
	exit 2
fi
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
src=${2:-$work/oracles.git}
if [ $# -eq 1 ]; then
	git clone --quiet --bare https://github.com/TanStack/oracles "$src"
fi
commit=$(git -C "$src" rev-parse --short=7 "$1^{commit}")
mkdir "$work/upstream"
git -C "$src" archive "$commit" | tar -x -C "$work/upstream"
(cd "$work/upstream" && npx -y pnpm@11.1.0 install --frozen-lockfile --ignore-scripts >&2)
cp -R "$here/record.ts" "$here/setup.ts" "$here/tsconfig.json" "$here/vitest.config.ts" "$here/scenarios" "$work"
ln -s upstream/packages/oracles/node_modules "$work/node_modules"
"$work/upstream/node_modules/.bin/tsc" -p "$work/tsconfig.json"
node "$work/record.ts" --commit "$commit" >&2
if cmp -s "$here/recorded.json" "$work/recorded.json"; then
	echo "no difference from recorded.json at $commit"
	exit 0
fi
diff -u "$here/recorded.json" "$work/recorded.json" || :
cp "$work/recorded.json" "$here/recorded.json"
echo "recorded.json now holds the recording at $commit" >&2
exit 1
