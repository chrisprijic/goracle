#!/usr/bin/env bash
set -euo pipefail
export GOWORK=off ORACLE_RUNS_MULTIPLIER=1
root=$PWD
base=$(git rev-parse --verify "${1:?supply a base revision}^{commit}")
out=$(mktemp -d "${TMPDIR:-/tmp}/goracle-self.XXXXXXXX")
echo "Comparing $base against the checkout. Evidence in $out"
if [[ -n ${GITHUB_OUTPUT:-} ]]; then
  echo "reports=$out" >> "$GITHUB_OUTPUT"
fi
mkdir "$out/previous"
git archive "$base" | tar -x -C "$out/previous"

campaigns() (
  cd "$1"
  side=$out/$2
  mkdir -p "$side/scheduler" "$side/faults"
  go build -o "$side/goracle" ./cmd/goracle
  for file in *.go; do
    [[ $file == *_test.go ]] || cp "$file" "$side/scheduler/"
  done
  cp -R go.mod internal site schedule_test.go "$side/scheduler/"
  if [[ $2 == base && $base == a4356539d5eacb2802cabfc7c5ec5d70a855648f ]]; then
    echo "First comparison. Apply the new FIFO, Step and cut tests to the pre-fix base."
    cp "$root"/{schedule,cut}_oracle_test.go "$side/scheduler/"
    cp "$root/internal/selfcheck/testdata/faults/schedule.json" "$side/faults/"
  else
    cp schedule_oracle_test.go schedule_word_oracle_test.go cut_oracle_test.go "$side/scheduler/"
    cp internal/selfcheck/testdata/faults/*.json "$side/faults/"
  fi

  gaps() {
    "$side/goracle" gaps --seed 42 --no-store --contexts 3 --out "$side/$1" --package "$2" --source "$3" "${@:4}"
  }
  gaps schedule.go "$side/scheduler" schedule.go --mutants "$side/faults"
  gaps quota.go examples/quota quota.go
  gaps find.go examples/search find.go
  gaps queryids.go examples/queryids queryids.go
  for mode in strong weak sibling; do
    status=0
    ORACLES_FIXTURE=$mode gaps "$mode" testdata/threshold threshold.go --fail-on-gaps || status=$?
    [[ $status == 1 ]] || { echo "Unexpected $mode status $status"; exit 1; }
  done
)
campaigns "$out/previous" base
campaigns "$root" candidate
go run ./internal/selfcheck "$base" "$out" 2>&1 | tee -a "${GITHUB_STEP_SUMMARY:-$out/summary.md}"
