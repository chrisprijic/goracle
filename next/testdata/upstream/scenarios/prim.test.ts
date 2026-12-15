import fc from 'fast-check'
import { oracleProperty, pass } from '@tanstack/oracles'
import { law, owns } from './common.ts'

oracleProperty({
  id: 'PRIM',
  law,
  owns,
  histories: {
    arbitrary: fc.integer({ min: 0, max: 99 }),
    runs: 20,
    fixedSeeds: [1, 2, 3],
    bases: 5,
    states: ['s'],
    constructed: [{ name: 'c', enters: ['s'], build: (h) => (h % 2) * 40 }],
  },
  model: () => 0,
  driver: (_, observe) => observe('a', 0),
  check: () => pass,
})
