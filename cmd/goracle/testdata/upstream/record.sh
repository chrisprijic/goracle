#!/bin/sh
# Records how upstream TanStack Oracles judges the generated cases at COMMIT,
# taken from CHECKOUT or else cloned, and reports how the recording differs
# from judging.json. README.md, "Record", describes it.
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
git -C "$src" archive "$commit" packages/oracles/oracle-gaps | tar -x -C "$work/upstream"
node "$here/record.mjs" "$work/upstream" "$commit" >"$work/judging.json"
if cmp -s "$here/judging.json" "$work/judging.json"; then
	echo "no difference from judging.json at $commit"
	exit 0
fi
diff -u "$here/judging.json" "$work/judging.json" || :
cp "$work/judging.json" "$here/judging.json"
echo "judging.json now holds the recording at $commit" >&2
exit 1
