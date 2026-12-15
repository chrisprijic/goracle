import fc from 'fast-check'
import { oracleProperty } from '@tanstack/oracles'
import { lastEquals, law, owns } from './common.ts'

oracleProperty({
  id: 'FIX',
  law,
  owns,
  histories: {
    arbitrary: fc.integer({ min: 0, max: 1_000_000 }),
    runs: 100,
    fixedSeeds: [1],
    fixed: [{ name: 'regression', history: 777_777 }],
  },
  model: (h) => h !== 777_777,
  driver: (_, observe) => observe('a', true),
  check: lastEquals,
})
