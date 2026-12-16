import { beforeEach, vi } from 'vitest'

/**
 * What upstream reported about one test besides its error: the last law
 * violation it raised (its gap-report hook), fast-check's run details of a
 * campaign unit, and the reach counts it printed.
 */
export interface Observed {
  verdict?: { law: string; checkpoint: string }
  run?: { counterexample: unknown; numShrinks: number }
  reach?: Record<string, number>
}

declare module 'vitest' {
  interface TaskMeta {
    observed?: Observed
  }
}

const current = vi.hoisted(() => ({
  observed: undefined as Observed | undefined,
}))

beforeEach(({ task }) => {
  current.observed = task.meta.observed = {}
})

// Every law violation upstream raises reports here, shrink candidates
// included. For a unit that fails under a law, the last report is the
// verdict of the history fast-check settles on.
globalThis.__oracleVerdict = ({ law, checkpoint }) => {
  if (current.observed) current.observed.verdict = { law, checkpoint }
}

vi.mock('fast-check', async (importOriginal) => {
  const fc = await importOriginal<typeof import('fast-check')>()
  const check = async (...args: Parameters<typeof fc.check>) => {
    const details = await fc.check(...args)
    if (current.observed)
      current.observed.run = {
        counterexample: (
          details.counterexample as ReadonlyArray<unknown> | null
        )?.[0],
        numShrinks: details.numShrinks,
      }
    return details
  }
  return { ...fc, check, default: { ...fc.default, check } }
})

const write = process.stdout.write.bind(process.stdout)
process.stdout.write = ((chunk: unknown, ...rest: Array<never>) => {
  const reach = /^\S+ .* reach (\{.*\})\n$/.exec(String(chunk))
  if (reach && current.observed) current.observed.reach = JSON.parse(reach[1]!)
  return write(chunk as string, ...rest)
}) as typeof process.stdout.write
