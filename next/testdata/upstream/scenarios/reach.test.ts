import fc from 'fast-check'
import { oracleProperty, pass } from '@tanstack/oracles'
import { law, owns } from './common.ts'

oracleProperty({
  id: 'R',
  law,
  owns,
  histories: {
    arbitrary: fc.integer({ min: 0, max: 99 }),
    runs: 20,
    fixedSeeds: [1],
    bases: 1,
    states: ['s'],
    constructed: [{ name: 'c', enters: ['s'], build: (h) => h }],
    fixed: [{ name: 'f', history: 5, enters: ['s'] }],
  },
  model: () => 0,
  driver: (_, observe) => observe('a', 0),
  check: () => pass,
})

oracleProperty({
  id: 'R enumerated',
  law,
  owns,
  histories: { enumerated: [1, 2], states: ['s'] },
  model: () => 0,
  driver: (_, observe) => observe('a', 0),
  check: () => pass,
})
