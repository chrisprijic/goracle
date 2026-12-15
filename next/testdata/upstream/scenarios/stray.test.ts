import fc from 'fast-check'
import { oracleProperty } from '@tanstack/oracles'
import { lastEquals, law, owns } from './common.ts'

oracleProperty({
  id: 'STRAY',
  law,
  owns,
  histories: {
    arbitrary: fc.integer({ min: 0, max: 999 }),
    runs: 50,
    fixedSeeds: [1],
    bases: 1,
    states: ['s'],
    constructed: [{ name: 'c', enters: ['s'], build: () => 777 }],
  },
  model: () => true,
  driver: (h, observe) => {
    observe('reach', h === 0 ? 'stray' : 's')
    observe('a', h !== 777)
  },
  check: lastEquals,
})
