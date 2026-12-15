import fc from 'fast-check'
import { oracleProperty } from '@tanstack/oracles'
import { lastEquals, law, owns } from './common.ts'

oracleProperty({
  id: 'M',
  law,
  owns,
  histories: {
    arbitrary: fc.integer({ min: 0, max: 59_999 }),
    runs: 50,
    fixedSeeds: [1, 2, 3],
  },
  model: () => true,
  driver: (h: number, observe) => observe('a', h < 300),
  check: lastEquals,
})
