import fc from 'fast-check'
import { oracleProperty, pass } from '@tanstack/oracles'
import { law, owns } from './common.ts'

oracleProperty({
  id: 'A',
  law,
  owns,
  histories: {
    arbitrary: fc.array(fc.integer({ min: 0, max: 999 }), {
      minLength: 5,
      maxLength: 24,
    }),
    runs: 50,
    fixedSeeds: [],
  },
  model: () => [],
  driver: (h) => {
    for (const x of h)
      if (x >= 10) throw new Error(`index out of range [${x}] with length 3`)
  },
  check: () => pass,
})
