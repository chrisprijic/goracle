import fc from 'fast-check'
import { oracleProperty } from '@tanstack/oracles'
import { lastEquals, law, owns } from './common.ts'

oracleProperty({
  id: 'dr',
  law,
  owns,
  histories: {
    arbitrary: fc.integer({ min: 0, max: 255 }),
    runs: 1,
    fixedSeeds: [1],
    bases: 1,
    drawnBases: 40,
    states: ['s'],
    constructed: [{ name: 'c', enters: ['s'], build: (h) => h }],
  },
  model: () => true,
  driver: (h: number, observe) => {
    observe('reach', 's')
    observe('a', h < 200)
  },
  check: lastEquals,
})
