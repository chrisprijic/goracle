// Records what upstream's gap check decides for generated cases, and writes
// the cases with its decisions to standard output. README.md describes both.
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'

const [checkout, commit, count = 1500, seed = 1] = process.argv.slice(2)
const load = (name) =>
  import(pathToFileURL(join(checkout, 'packages/oracles/oracle-gaps', name)))
const classify = await load('classify.mjs')
const plan = await load('plan.mjs')

const MUTANT = 7
const keyOf = (t) => `${t.file} > ${t.name}`

// One unit per test file, as one Vitest run of `tests` gives them. `of`
// picks how each test went in that run: its first run, changed by what the
// case holds for a later one.
function unitsOf(tests, of) {
  const files = [...new Set(tests.map((t) => t.file))]
  return files.map((file) => {
    const unit = {
      file, seconds: 1, timedOut: false, setupErrors: [], unhandled: [],
      tests: [], rows: [],
    }
    for (const t of tests.filter((t) => t.file === file)) {
      const ran = { ...t.first, ...of(t) }
      const key = keyOf(t)
      const route = t.route || undefined
      if (ran.end === 'spin' || ran.end === 'idle') {
        // The cut ends the file's copy, which this test has to itself.
        unit.timedOut = true
        unit.cause = ran.end === 'spin' ? 'spin' : 'no progress'
        unit.spunBy = key
        unit.builtIn = [{ key, test: t.name, route, clocked: ran.clocked }]
        unit.earlyVerdicts = ran.law ? [{ test: t.name, law: ran.law, route }] : []
        continue
      }
      const message = {
        driver: 'boom',
        timeout: 'Test timed out in 5000ms.',
      }[ran.end] ?? (ran.law ? 'violated' : undefined)
      unit.tests.push({ key, fullName: t.name, state: message ? 'failed' : 'passed', message })
      unit.rows.push([key, {
        hash: '', observed: ran.observed ?? 'a', route,
        hits: t.reaches ? [MUTANT] : [],
        infected: ran.infected ? [MUTANT] : [],
        operands: ran.operands ? [[MUTANT, ran.operands.map((n) => ['number', String(n)])]] : [],
        calls: ran.calls ?? 100, clocked: ran.clocked, work: t.ratio,
        verdicts: ran.law ? [{ law: ran.law, route }] : [],
      }])
    }
    return unit
  })
}

// What a case's mutant is decided as, by the same calls and in the same
// order as upstream's check makes them.
function decide(c) {
  const first = classify.passOf([unitsOf(c.tests, () => undefined)])
  const second = classify.passOf([unitsOf(c.tests, (t) => t.second)])
  const baseline = classify.baselineOf(first.rows, second.rows, [...first.failing.values()].flat())
  const files = new Set(c.tests.map((t) => t.file))
  const listed = c.listed === false ? new Set() : files
  const mutant = { number: MUTANT, ...c.mutant }
  // An ordinary test always reaches the mutant, so needsOrdinary answers
  // for the outcome alone.
  const targets = classify.targetsOf(mutant, baseline, files, files)
  targets.testKeys = ['ordinary > test']
  // The check runs no mutant that no owner reached.
  const units = !c.authored && targets.oracleKeys.length === 0
    ? []
    : unitsOf(c.tests, (t) => t.run).map((u) => plan.countOnly(u, baseline.work))
  const judged = c.authored
    ? classify.judgeAuthored(units, baseline, listed)
    : classify.judgeMutant(mutant, { owners: files, listed, targets, units, baseline })
  const r = classify.blockedOr(judged,
    classify.blockersOf(files, first, c.authored ? undefined : targets, baseline, units))
  const names = (keys) => keys?.map((key) => key.split(' > ').at(-1))
  return {
    outcome: r.outcome, class: r.class, detected: r.detectedOutcome,
    by: r.by, laws: r.laws, randomAlso: r.randomAlso || undefined,
    changed: r.changedTests?.length ? names(r.changedTests) : undefined,
    bound: r.work?.bound, worked: r.work && names([r.work.test])[0],
    wanted: r.wanted, infectedBy: r.infectedBy && names([r.infectedBy])[0],
    operands: r.operands?.length ? r.operands : undefined,
    blockedBy: names(r.blockedBy), failedBy: names(r.failedBy),
    ordinary: classify.needsOrdinary(r, targets) || undefined,
  }
}

// A small generator, so that the same cases come out on every machine.
let state = Number(seed)
const below = (n) => {
  state = (state * 48271) % 2147483647
  return state % n
}
const pick = (...of) => of[below(of.length)]
const some = (percent, value) => (below(100) < percent ? value : undefined)

const MUTANTS = [
  { operator: 'if-true', original: 'n > 0' },
  { operator: 'if-false', original: 'n > 0' },
  { operator: 'binary-swap', original: '>' },
  { operator: 'binary-swap', original: '&&' },
  { operator: 'arithmetic-swap', original: '+' },
  { operator: 'delete-call', original: 'f()' },
]

function generated() {
  const names = ['T1', 'T2', 'T3'].slice(0, 1 + below(3))
  let file = 0
  const tests = names.map((name) => {
    const t = {
      name, file: `f${file}`,
      route: pick('case', 'fixed history', 'fixed seed', 'fixed seed', 'random seed', 'calibration', ''),
      reaches: some(75, true), ratio: some(30, 1.1),
      first: {
        infected: some(40, true), clocked: some(10, true),
        operands: some(40, [below(3), below(3)]),
        ...some(15, { law: 'strict' }), ...some(5, { end: pick('driver', 'timeout') }),
      },
    }
    // What a later run holds that differs from the first.
    t.second = { ...some(10, { observed: 'b' }), ...some(10, { calls: 101 }) }
    t.run = {
      ...some(20, { observed: 'c' }), ...some(30, { calls: pick(90, 105, 110, 111, 250) }),
      ...some(35, { law: pick('balance', 'limit', 'reach agreement') }),
      ...some(12, { end: pick('driver', 'timeout') }), ...some(8, { clocked: true }),
    }
    file += below(2)
    return t
  })
  // A cut needs a file of its own.
  const last = tests.at(-1)
  if (below(100) < 15 && tests.filter((t) => t.file === last.file).length === 1)
    last.run = { ...last.run, end: pick('spin', 'idle') }
  return {
    mutant: { ...pick(...MUTANTS), ...some(8, { evidence: 'dead code' }), ...some(8, { outside: 'a negative number' }) },
    listed: some(25, false), authored: some(10, true), tests,
  }
}

const cases = Array.from({ length: Number(count) }, generated)
const lines = cases.map((c) => JSON.stringify({ ...c, want: decide(c) }))
const limits = {
  // The most work of one test, and each unit's limit.
  unitWork: [0, 1, 999, 1000, 1001, 50_000].map((most) => [most, plan.callBudget(most)]),
  // The most work of one test of each owner file, and the mutant's budget.
  mutantWork: [[0], [9_999], [10_001], [6_000, 6_000], [40_000]].map((most) => [most, plan.workBudget(most)]),
  // The hang limit in ms, the unmutated seconds, and the backstop in ms.
  backstop: [[60_000, 0], [60_000, 1], [500, 2]].map(([hang, s]) => [hang, s, plan.backstopMs(hang, s)]),
  mutantMs: plan.MUTANT_LIMIT_MS,
}
console.log(`{"upstream":${JSON.stringify(commit)},\n"limits":${JSON.stringify(limits)},\n"cases":[\n${lines.join(',\n')}\n]}`)
