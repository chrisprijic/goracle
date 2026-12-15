import { oracleProperty } from '@tanstack/oracles'
import { lastEquals, law, owns } from './common.ts'

oracleProperty({
  id: 'I',
  law,
  owns,
  histories: [0, 1, 2],
  model: (h) => h,
  driver: (h, observe) => observe('a', h === 0 ? 9 : h),
  check: lastEquals,
  calibrations: [
    {
      name: 'plus one',
      law: 'l',
      corrupt: (trace) =>
        trace.map((o) => ({ ...o, value: (o.value as number) + 1 })),
    },
  ],
})
