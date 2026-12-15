import { readFileSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { parseArgs } from 'node:util'
import { startVitest } from 'vitest/node'
import type { TestCase, TestModule } from 'vitest/node'
import { scenarios } from './scenarios/catalog.ts'
import type { Field, Scenario } from './scenarios/catalog.ts'
import type { Fidelity } from './scenarios/fidelity.test.ts'
import type { Observed } from './setup.ts'

// Pins the run seed that random units and drawn bases use; an ordinary run
// draws it from Math.random.
const runSeed = 20261214

const root = dirname(fileURLToPath(import.meta.url))
const { values: args } = parseArgs({ options: { commit: { type: `string` } } })
const out = join(root, `recorded.json`)

interface Failure {
  name?: string
  message?: string
  cause?: Failure
}

interface Unit {
  property: string
  unit: string
  result: `pass` | `fail` | `skip`
  kind?: string
  law?: string
  checkpoint?: string
  history?: unknown
  shrinks?: number
  seed?: number
  path?: string
  drawnBase?: number
  cause?: string
  reach?: Record<string, number>
  message?: ReadonlyArray<string>
  chance?: ReadonlyArray<Field>
}

const classKinds: Readonly<Record<string, string>> = {
  OracleViolation: `law`,
  OracleModelError: `model`,
  OracleDataError: `data`,
}

// Upstream throws plain errors for these; only their text tells them apart.
const textKinds: ReadonlyArray<readonly [string, RegExp]> = [
  [`timeout`, /^Test timed out in \d+ms/],
  [`determinism`, /: two runs of ".*" recorded different traces/],
  [
    `undeclared`,
    /: a history entered ".*", which the property does not declare\./,
  ],
  [`constructed-reach`, /: constructed history ".*" did not enter /],
  [`fixed-reach`, /: fixed history ".*" did not enter /],
  [`enumerated-reach`, /: no enumerated history entered /],
  [`calibration`, /: calibration ".*"/],
]

const kindOf = (failure: Failure) =>
  classKinds[failure.name ?? ``] ??
  textKinds.find(([, text]) => text.test(failure.message ?? ``))?.[0] ??
  `setup`

const firstLine = (text = ``) => text.split(`\n`)[0]!

/** The leading lines of a message, before its history, commands and hints. */
function leadingLines(message = ``): Array<string> {
  const lines: Array<string> = []
  for (const line of message.split(`\n`)) {
    if (/^(History|Authority|Known limits|Rerun|Replay|Hint)\b/.test(line))
      break
    lines.push(line.replaceAll(root, `.`))
    if (lines.length === 3) break
  }
  return lines
}

/** The variables of the Replay line that a campaign unit's failure prints. */
function replayOf(failure: Failure | undefined) {
  const line = /^Replay: (.*)$/m.exec(failure?.message ?? ``)?.[1]
  if (line === undefined) return undefined
  const read = (name: string) =>
    new RegExp(`ORACLE_${name}=(?:'([^']*)'|(\\S+))`)
      .exec(line)
      ?.slice(1)
      .find((value) => value !== undefined)
  return {
    seed: Number(read(`SEED`)),
    path: read(`PATH`)!,
    property: read(`PROPERTY`)!,
    unit: read(`UNIT`)!,
  }
}

const isCampaign = (unit: string) => /^(fixed|random) seed/.test(unit)
const propertyOf = (test: TestCase) =>
  test.parent.type === `suite` ? test.parent.name : ``

/** Fields that every campaign unit owes to its stream, plus the scenario's own. */
function chanceOf(scenario: Scenario, unit: string): Set<Field> {
  const fields = new Set<Field>(
    isCampaign(unit) ? [`path`, `shrinks`, `reach`] : [],
  )
  if (unit.startsWith(`random seed`)) fields.add(`seed`)
  if (unit.startsWith(`determinism: generated`)) fields.add(`message`)
  for (const [units, extra] of scenario.chance ?? [])
    if (units.test(unit)) extra.forEach((field) => fields.add(field))
  return fields
}

function unitOf(scenario: Scenario, test: TestCase): Unit {
  const { state, errors } = test.result()
  const observed: Observed = test.meta().observed ?? {}
  const top = errors?.[0] as Failure | undefined
  const decisive = isCampaign(test.name) && top?.cause ? top.cause : top
  const kind = decisive && kindOf(decisive)
  const replay = replayOf(top)
  const drawn = /^Drawn base: example (\d+)/m.exec(top?.message ?? ``)?.[1]
  const unit: Unit = {
    property: propertyOf(test),
    unit: test.name,
    result: state === `passed` ? `pass` : state === `failed` ? `fail` : `skip`,
    kind,
    ...(kind === `law` ? observed.verdict : {}),
    ...(state === `failed` && observed.run
      ? {
          history: observed.run.counterexample,
          shrinks: observed.run.numShrinks,
        }
      : {}),
    seed: replay?.seed,
    path: replay?.path,
    drawnBase: drawn === undefined ? undefined : Number(drawn),
    cause: decisive?.cause && firstLine(decisive.cause.message),
    reach: observed.reach,
    message: decisive && leadingLines(decisive.message),
  }
  const chance = chanceOf(scenario, test.name)
  const fields = Object.keys(unit) as Array<keyof Unit>
  return {
    ...unit,
    chance: fields.filter(
      (field): field is Field =>
        chance.has(field as Field) && unit[field] !== undefined,
    ),
  }
}

/** Runs scenario files under Vitest with only the given oracle variables set. */
async function run(
  files: ReadonlyArray<string>,
  env: Readonly<Record<string, string>>,
): Promise<Array<TestCase>> {
  for (const name of Object.keys(process.env))
    if (name.startsWith(`ORACLE_`)) delete process.env[name]
  Object.assign(process.env, env)
  let modules: ReadonlyArray<TestModule> = []
  const vitest = await startVitest(
    `test`,
    files.map((file) => `scenarios/${file}`),
    {
      root,
      watch: false,
      reporters: [{ onTestRunEnd: (finished) => void (modules = finished) }],
    },
  )
  await vitest.close()
  process.exitCode = 0
  return modules.flatMap((module) => [...module.children.allTests()])
}

const fileOf = (test: TestCase) => test.module.moduleId.split(`/`).at(-1)!

/** The share of fixed-seed campaigns of `property` that found the bug. */
function shareOf(property: string, tests: ReadonlyArray<TestCase>, runs = 0) {
  const campaigns = tests.filter(
    (test) =>
      propertyOf(test) === property && test.name.startsWith(`fixed seed`),
  )
  const found = campaigns.filter((test) => test.result().state === `failed`)
  return { property, runs, campaigns: campaigns.length, found: found.length }
}

async function record(scenario: Scenario, tests: ReadonlyArray<TestCase>) {
  const own = tests.filter((test) => fileOf(test) === scenario.file)
  const units = own
    .filter((test) => propertyOf(test) !== scenario.share)
    .map((test) => unitOf(scenario, test))
  return {
    id: scenario.id,
    shows: scenario.shows,
    source: scenario.source,
    units,
    share: scenario.share && shareOf(scenario.share, own, scenario.source.runs),
    replays: scenario.replay && (await replaysOf(scenario, units)),
  }
}

/**
 * The first failing campaign unit's Replay line, run as printed, and, when
 * it names a drawn base, run again with the unit's own fixed seed.
 */
async function replaysOf(scenario: Scenario, units: ReadonlyArray<Unit>) {
  const failing = units.find((unit) => unit.path !== undefined)
  if (failing === undefined) return []
  const printed = {
    seed: failing.seed!,
    path: failing.path!,
    property: failing.property,
    unit: failing.unit.replace(/^fixed seed -?\d+: /, `random seed: `),
  }
  const own = Number(/^fixed seed (-?\d+):/.exec(failing.unit)?.[1])
  const envs =
    failing.drawnBase === undefined
      ? [printed]
      : [printed, { ...printed, seed: own }]
  const replays = []
  for (const env of envs) {
    const tests = await run([scenario.file], {
      ORACLE_SEED: String(env.seed),
      ORACLE_PATH: env.path,
      ORACLE_PROPERTY: env.property,
      ORACLE_UNIT: env.unit,
    })
    replays.push({
      of: failing.unit,
      env,
      units: tests
        .filter((test) => test.result().state !== `skipped`)
        .map((test) => unitOf(scenario, test)),
    })
  }
  return replays
}

const isUnit = (value: object) => `unit` in value && `result` in value

/**
 * JSON with one unit, or any value that fits in 100 characters, per line, so
 * the file stays short and a diff names the units that changed.
 */
function format(value: unknown, indent = ``): string {
  const line = JSON.stringify(value)
  if (value === null || typeof value !== `object`) return line
  if (isUnit(value) || line.length <= 100) return line
  const inner = `${indent}  `
  const entries = Array.isArray(value)
    ? value.map((item) => `${inner}${format(item, inner)}`)
    : Object.entries(value)
        .filter(([, item]) => item !== undefined)
        .map(
          ([key, item]) =>
            `${inner}${JSON.stringify(key)}: ${format(item, inner)}`,
        )
  const [open, close] = Array.isArray(value) ? [`[`, `]`] : [`{`, `}`]
  return `${open}\n${entries.join(`,\n`)}\n${indent}${close}`
}

const versionOf = (name: string) =>
  (
    JSON.parse(
      readFileSync(join(root, `node_modules`, name, `package.json`), `utf8`),
    ) as { version: string }
  ).version

const tests = await run(
  scenarios.map(({ file }) => file),
  { ORACLE_SEED: String(runSeed) },
)
const recorded = {
  upstream: {
    commit: args.commit,
    fastCheck: versionOf(`fast-check`),
    vitest: versionOf(`vitest`),
  },
  runSeed,
  scenarios: [] as Array<Awaited<ReturnType<typeof record>>>,
}
for (const scenario of scenarios)
  recorded.scenarios.push(await record(scenario, tests))
// Custom campaigns' failure fidelity, one sequence of calls per test.
const fidelity: Array<Fidelity> = (await run([`fidelity.test.ts`], {})).map(
  (test) => test.meta().fidelity!,
)
writeFileSync(out, `${format({ ...recorded, fidelity })}\n`)
process.stderr.write(
  `recorded ${recorded.scenarios.length} scenarios, ${tests.length} tests, to ${out}\n`,
)
