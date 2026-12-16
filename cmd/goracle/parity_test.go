package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/route"
)

const referenceCommit = "ef99779e3cee77c93fa87e4792f38e0084d294ac"
const verdictDigest = "9adfb0780d1ddfd99418e5b31910b6e83c72a075faabe3df8c52778fdc16e2be"

func upstream(t *testing.T, root string, events []evidence.Record) []string {
	t.Helper()
	ref, err := exec.Command("git", "-C", root, "rev-parse", "HEAD").Output()
	if err != nil || strings.TrimSpace(string(ref)) != referenceCommit {
		t.Fatalf("ORACLES_REFERENCE must be at %s", referenceCommit)
	}
	if err := exec.Command("git", "-C", root, "diff", "--quiet", "HEAD", "--", "packages/oracles/oracle-gaps").Run(); err != nil {
		t.Fatal("reference classifier has uncommitted changes")
	}
	file, err := filepath.Abs(filepath.Join(root, "packages", "oracles", "oracle-gaps", "classify.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	buf, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	script := `
import {pathToFileURL} from 'node:url'
const {outcomeOf} = await import(pathToFileURL(process.argv[1]))
const events = JSON.parse(process.argv[2])
const unit = ({Route,Kind,Law},i) => ({
 file:String(i), setupErrors:[], unhandled:[],
 rows:[[i,{route:Route,verdicts:Law?[{law:Law}]:[]}]],
 tests:[{key:i,fullName:String(i),state:Kind?'failed':'passed',message:Kind==='timeout'?'Test timed out':Kind}],
})
const result = []
for(const a of events) for(const b of events) for(const c of events) {
 const rows=[a,b,c]
 const excluded=new Set(rows.flatMap((r,i)=>r.Kind==='excluded'?[i]:[]))
 const v=outcomeOf(rows.map(unit),excluded)
 result.push([v.outcome,...(v.laws??[])].join('/'))
}
console.log(JSON.stringify(result))
`
	out, err := exec.Command("node", "--input-type=module", "-e", script, file, string(buf)).CombinedOutput()
	if err != nil {
		t.Fatalf("upstream: %v %s", err, out)
	}
	var expected []string
	if err := json.Unmarshal(out, &expected); err != nil {
		t.Fatal(err)
	}
	t.Logf("reference %s digest %s", referenceCommit, digest(expected))
	return expected
}

func TestUpstreamVerdicts(t *testing.T) {
	var events []evidence.Record
	for _, route := range []route.Route{route.Case, route.FixedHistory, route.FixedSeed, route.RandomSeed, route.Calibration, ""} {
		for _, kind := range []string{"", "driver", "timeout", "violation", "agreement"} {
			ev := checkRecord("", route)
			ev.Kind = kind
			if kind == "violation" {
				ev.Law = "balance"
			}
			if kind == "agreement" {
				ev.Kind, ev.Law = "violation", "reach agreement"
			}
			events = append(events, ev)
		}
	}
	events = append(events, evidence.Record{Route: route.Case, Kind: "violation", Law: "limit"}, evidence.Record{Route: route.FixedSeed, Kind: "excluded", Law: "ignored"})
	var expected []string
	if root := os.Getenv("ORACLES_REFERENCE"); root != "" {
		expected = upstream(t, root, events)
		if len(expected) != len(events)*len(events)*len(events) {
			t.Fatal("missing comparison")
		}
	}
	var actual []string
	for _, a := range events {
		for _, b := range events {
			for _, c := range events {
				base := baseline{rows: records{}, excluded: map[string]string{}}
				run := execution{Records: records{}}
				owners := []string{"0", "1", "2"}
				for i, row := range []evidence.Record{a, b, c} {
					name := owners[i]
					base.rows[name] = checkRecord(name, row.Route)
					if row.Kind == "excluded" {
						base.excluded[name] = "nondeterministic"
					}
					row.Key = base.rows[name].Key
					run.Records[name] = row
				}
				v := base.classify(result{Owners: owners}, owners, run)
				answer := strings.Join(append([]string{v.Outcome}, v.Laws...), "/")
				if expected != nil && expected[len(actual)] != answer {
					t.Fatalf("%v: got %s, upstream %s", run.Records, answer, expected[len(actual)])
				}
				actual = append(actual, answer)
			}
		}
	}
	if got := digest(actual); got != verdictDigest {
		t.Fatalf("classifier changed (%s), rerun with ORACLES_REFERENCE at %s", got, referenceCommit)
	}
	t.Logf("%d verdict triples match", len(actual))
}
