import { differs, oracleProperty, pass } from '@tanstack/oracles'
import type { Observation } from '@tanstack/oracles'
import { law, owns } from './common.ts'

const plusOne = (trace: ReadonlyArray<Observation>) =>
  trace.map((o) => ({ ...o, value: (o.value as number) + 1 }))

oracleProperty({
  id: 'CAL',
  law,
  owns,
  histories: [1, 2],
  model: (h) => h,
  driver: (h, observe) => observe('a', h),
  check: (_, trace, expected) =>
    differs('a', 'value', trace[0]!.value, expected) ?? pass,
  calibrations: [
    {
      name: 'catch',
      law: 'value',
      history: { enumerated: 0 },
      corrupt: plusOne,
    },
    {
      name: 'miss',
      law: 'value',
      history: { enumerated: 0 },
      corrupt: (trace) => trace,
    },
    {
      name: 'wrong law',
      law: 'order',
      history: { enumerated: 1 },
      driver: (h, observe) => observe('a', h + 1),
    },
    {
      name: 'wrong difference',
      law: 'value',
      difference: 'too large',
      history: { enumerated: 0 },
      corrupt: plusOne,
    },
  ],
})
