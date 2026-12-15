import fc from 'fast-check'
import { oracleProperty } from '@tanstack/oracles'
import { lastEquals, law, owns } from './common.ts'

oracleProperty({
  id: 'PROBE',
  law,
  owns,
  histories: {
    arbitrary: fc.integer({ min: 0, max: 99 }),
    runs: 100,
    fixedSeeds: [1],
    bases: 1,
    states: [{ name: 's', probe: 'shop#discount' }],
    constructed: [{ name: 'in', enters: ['s'], build: () => 80 }],
    fixed: [{ name: 'low', history: 10 }],
  },
  probeHistories: { s: { notEntered: { fixed: 'low' } } },
  predict: (h: number) => ({ s: h >= 50 }),
  model: (h) => h,
  driver: (h: number, observe) => {
    globalThis.__oracleProbe?.('shop#discount', h >= 60)
    observe('a', h)
  },
  check: lastEquals,
})
