import { differs, pass } from '@tanstack/oracles'
import type { Observation, OracleLaw, Verdict } from '@tanstack/oracles'

export const law: OracleLaw = { statement: 's', authority: 'a', limits: 'x' }
export const owns = ['x.ts']

/** Seeds 1 to n. */
export const seeds = (n: number) => Array.from({ length: n }, (_, i) => i + 1)

/** Law `l` at checkpoint `a`: the last observation equals the owed value. */
export const lastEquals = (
  _: unknown,
  trace: ReadonlyArray<Observation>,
  expected: unknown,
): Verdict => differs('a', 'l', trace.at(-1)?.value, expected) ?? pass
