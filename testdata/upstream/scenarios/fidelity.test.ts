import { test } from 'vitest'
import {
  OracleFailureReport,
  atOracleCheckpoint,
  createOracleFailureFidelity,
} from '@tanstack/oracles'

/**
 * One call of a custom campaign's run: `` passes, a law's name fails a
 * comparison marked with that law at checkpoint `x`, `!text` throws an
 * unmarked error with that text, and `a+!b` throws a joined error whose
 * first failure is law `a` and second the unmarked error `b`.
 */
type Step = string

/** What upstream's failure fidelity did with each step. */
export interface Fidelity {
  steps: ReadonlyArray<Step>
  /** `pass`, `report` when run threw a report, or `kept` when it returned after a failure. */
  outcomes: Array<string>
  /** The message of each report run threw, read when it was thrown. */
  reports: Array<string | null>
  /** The report assert adds when the campaign throws at the end. */
  final: string | null
}

declare module 'vitest' {
  interface TaskMeta {
    fidelity?: Fidelity
  }
}

const marked = (law: string) => {
  try {
    atOracleCheckpoint(law, `x`, () => {
      throw new Error(`differs`)
    })
  } catch (error) {
    return error
  }
  throw new Error(`unreachable`)
}

const failure = (part: Step) =>
  part.startsWith(`!`) ? new Error(part.slice(1)) : marked(part)

function body(step: Step): () => void {
  return () => {
    if (step === ``) return
    const parts = step.split(`+`)
    if (parts.length > 1)
      throw new AggregateError(parts.map(failure), `joined failure`)
    throw failure(step)
  }
}

const sequences: ReadonlyArray<ReadonlyArray<Step>> = [
  [`a`, `b`, ``, `a`],
  [`a`, `a`, `a`],
  [``, `b`, `a`, `b`, `a`],
  [`a`, `!boom`, `!boom`, `a`],
  [`!boom`, `!boom`, `a`],
  [`!boom`, `!bang`],
  [`b`, `a+b`, `b+a`],
  [`!read+a`, `!read+b`, `a+!read`, `!read`],
  [``, ``],
]

for (const steps of sequences)
  test(steps.join(` `) || `passes`, async ({ task }) => {
    const fidelity = createOracleFailureFidelity<number>()
    const seen: Fidelity = { steps, outcomes: [], reports: [], final: null }
    try {
      await fidelity.assert(async () => {
        for (const [i, step] of steps.entries()) {
          try {
            await fidelity.run(i + 1, body(step))
            seen.outcomes.push(step === `` ? `pass` : `kept`)
            seen.reports.push(null)
          } catch (error) {
            if (!(error instanceof OracleFailureReport)) throw error
            seen.outcomes.push(`report`)
            seen.reports.push(error.message)
          }
        }
        throw new Error(`campaign ended`)
      })
    } catch (error) {
      const errors = (error as AggregateError).errors ?? []
      seen.final = errors[1] instanceof OracleFailureReport ? errors[1].message : null
    }
    task.meta.fidelity = seen
  })
