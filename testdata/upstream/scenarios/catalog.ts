/** A field of a unit's record. */
export type Field =
  | `result`
  | `kind`
  | `law`
  | `checkpoint`
  | `history`
  | `shrinks`
  | `seed`
  | `path`
  | `drawnBase`
  | `cause`
  | `reach`
  | `message`

/** One scenario: its test file, what it shows, and where its histories come from. */
export interface Scenario {
  id: string
  file: string
  shows: string
  source: {
    domain: string
    runs?: number
    seeds?: ReadonlyArray<number>
    /** Where the source differs from the Go scenario it ports. */
    note?: string
  }
  /**
   * Fields that depend on the random stream or on the shrinker's search
   * order, by unit name, beyond the ones every campaign unit has.
   */
  chance?: ReadonlyArray<readonly [RegExp, ReadonlyArray<Field>]>
  /** A property whose fixed-seed units measure how many campaigns find the bug. */
  share?: string
  /**
   * Replay the first failing unit's printed Replay line, and for a drawn
   * base the same line with the unit's own fixed seed, and record each run.
   */
  replay?: true
}

const tenSeeds = [1, 2, 3, 4, 5, 6, 7, 8, 9, 10]
/** A campaign unit, fixed seed or random, of one construction or `generated`. */
const campaign = (unit: string) => new RegExp(`seed[^:]*: ${unit}$`)
const generated = campaign(`generated`)
const sampled = /^determinism: generated/

export const scenarios: ReadonlyArray<Scenario> = [
  {
    id: `C0`,
    file: `c0.test.ts`,
    shows: `A bug only at 0, the minimum of a wide domain: whether one campaign of 100 runs finds it.`,
    source: { domain: `integer 0..1,000,000`, runs: 100, seeds: tenSeeds },
    chance: [[generated, [`result`]]],
    share: `C0 share`,
  },
  {
    id: `C`,
    file: `c.test.ts`,
    shows: `A bug only at 1,000,000, the maximum of the domain: whether one campaign of 100 runs finds it.`,
    source: { domain: `integer 0..1,000,000`, runs: 100, seeds: tenSeeds },
    chance: [[generated, [`result`]]],
    share: `C share`,
  },
  {
    id: `M`,
    file: `m.test.ts`,
    shows: `The smallest failing integer is 300: the shrink must reach the exact boundary.`,
    source: { domain: `integer 0..59,999`, runs: 50, seeds: [1, 2, 3] },
  },
  {
    id: `A`,
    file: `a.test.ts`,
    shows: `A driver throws with the value in its message: the shrink keeps the error kind and ends at one element of 10.`,
    source: {
      domain: `arrays of 5 to 24 integers 0..999`,
      runs: 50,
      seeds: [],
    },
    chance: [
      [generated, [`history`]],
      [sampled, [`result`]],
    ],
  },
  {
    id: `K`,
    file: `k.test.ts`,
    shows: `One law, a checkpoint named per step: the shrink keeps the law across checkpoints and ends at one or two elements.`,
    source: {
      domain: `arrays of 1 to 20 integers 0..199`,
      runs: 50,
      seeds: [1, 2, 3, 4, 5, 6],
    },
    chance: [[generated, [`history`, `checkpoint`, `message`]]],
  },
  {
    id: `B`,
    file: `b.test.ts`,
    shows: `The check throws on a trace a driver error cut short: the driver's error decides.`,
    source: { domain: `cases [1]` },
  },
  {
    id: `B2`,
    file: `b2.test.ts`,
    shows: `The model throws on a trace a driver error cut short: a model error that quotes the driver's error.`,
    source: { domain: `cases [1]` },
  },
  {
    id: `D`,
    file: `d.test.ts`,
    shows: `A driver that never returns under a 1000 ms timeout: the case and its determinism test time out.`,
    source: { domain: `cases [0]` },
  },
  {
    id: `E`,
    file: `e.test.ts`,
    shows: `An observation that changes between runs: the determinism test shows both runs.`,
    source: { domain: `cases [1, 2, 3]` },
  },
  {
    id: `I`,
    file: `i.test.ts`,
    shows: `An unbound calibration while an unrelated case fails: the candidate search skips that case and passes.`,
    source: { domain: `cases [0, 1, 2]` },
  },
  {
    id: `dr`,
    file: `dr.test.ts`,
    shows: `A fixed-seed construction fails only on a base drawn from the run seed: the Replay line names the run seed, and replaying it fails again.`,
    source: {
      domain: `integer 0..255, 1 base and 40 drawn bases`,
      runs: 1,
      seeds: [1],
    },
    chance: [
      [campaign(`c`), [`result`, `drawnBase`, `seed`]],
      [generated, [`result`]],
    ],
    replay: true,
  },
  {
    id: `H`,
    file: `h.test.ts`,
    shows: `A case enters an undeclared state and also breaks the law: the undeclared state decides.`,
    source: { domain: `cases [1], states [ok]` },
  },
  {
    id: `H2`,
    file: `h2.test.ts`,
    shows: `A state reached while none is declared: an open domain passes.`,
    source: { domain: `cases [1]` },
  },
  {
    id: `R`,
    file: `reach.test.ts`,
    shows: `Reach obligations never met: a construction fails at depth zero without shrinking, a fixed history fails, and the enumerated reach unit fails.`,
    source: { domain: `integer 0..99`, runs: 20, seeds: [1] },
    chance: [[campaign(`c`), [`history`]]],
  },
  {
    id: `PRIM`,
    file: `prim.test.ts`,
    shows: `A construction of numbers that misses its state: a shrink child equal to another of its bases counts as constructed, so the shrink moves from 40 to 0.`,
    source: { domain: `integer 0..99, 5 bases`, runs: 20, seeds: [1, 2, 3] },
  },
  {
    id: `BUILT`,
    file: `built.test.ts`,
    shows: `A construction fails: the shrink walks the arbitrary from the built history and leaves the construction's image.`,
    source: {
      domain: `arrays of up to 8 integers 0..999,999`,
      runs: 20,
      seeds: [1],
    },
  },
  {
    id: `FIX`,
    file: `fixed.test.ts`,
    shows: `A failing fixed history the campaigns never draw: its own unit fails after the campaign units, with no shrink.`,
    source: { domain: `integer 0..1,000,000`, runs: 100, seeds: [1] },
  },
  {
    id: `CAL`,
    file: `cal.test.ts`,
    shows: `Bound calibrations that catch, miss, get the wrong law, and get the wrong difference.`,
    source: { domain: `cases [1, 2]` },
  },
  {
    id: `LAWS`,
    file: `laws.test.ts`,
    shows: `Two laws in one check: a shrink keeps the first failure's law while smaller histories break the other.`,
    source: {
      domain: `arrays of up to 6 integers 0..999`,
      runs: 50,
      seeds: [1],
    },
    chance: [[generated, [`law`, `history`, `message`]]],
  },
  {
    id: `MODEL`,
    file: `model.test.ts`,
    shows: `A model and a resolve that throw without a driver error: the error passes through as is and shares a kind with driver errors.`,
    source: { domain: `integer 0..1,000`, runs: 50, seeds: [1] },
    chance: [[sampled, [`result`]]],
  },
  {
    id: `REJ`,
    file: `reject.test.ts`,
    shows: `An async driver rejects after it observed: a recorded violation wins and keeps the rejection as its cause; otherwise the rejection decides.`,
    source: { domain: `cases [1, 2, 3]` },
  },
  {
    id: `STRAY`,
    file: `stray.test.ts`,
    shows: `A closed domain: a construction breaks the law, and a smaller history enters an undeclared state, which replaces the law in the shrink.`,
    source: { domain: `integer 0..999`, runs: 50, seeds: [1] },
    chance: [[generated, [`result`, `kind`, `history`, `message`]]],
  },
  {
    id: `DATA`,
    file: `data.test.ts`,
    shows: `An observation outside the data domain that the driver swallows: the history still fails with a data error.`,
    source: { domain: `cases [1, 2]` },
  },
  {
    id: `PROBE`,
    file: `probe.test.ts`,
    shows: `A probe-bound state whose probe disagrees with predict on 50..59: the agreement law fails, and both forced probe calibrations pass.`,
    source: { domain: `integer 0..99`, runs: 100, seeds: [1] },
  },
  {
    id: `CLOCK`,
    file: `clock.test.ts`,
    shows: `A controlled clock cuts a history that never goes quiet: the trace up to the cut is judged, a violation recorded before the cut wins, and an observation or driver error after it does not decide. A schedule from data releases held tasks in the order its choices give.`,
    source: {
      domain: `cases [0, 1, 2, 3, 4] and [0, 1, 2]`,
      note: `Upstream's clock stops after 100 timer firings. The Go port's stops after one second of virtual time.`,
    },
  },
]
