import fc from 'fast-check'
import { oracleProperty } from '@tanstack/oracles'
import { lastEquals, law, owns } from './common.ts'

const mark = 424_242

oracleProperty({
  id: 'BUILT',
  law,
  owns,
  histories: {
    arbitrary: fc.array(fc.integer({ min: 0, max: 999_999 }), {
      maxLength: 8,
    }),
    runs: 20,
    fixedSeeds: [1],
    bases: 1,
    constructed: [
      {
        name: 'marked',
        enters: [],
        build: (base) => [mark, ...base.slice(0, 6), 1],
      },
    ],
  },
  model: () => true,
  driver: (h: ReadonlyArray<number>, observe) => observe('a', h[0] !== mark),
  check: lastEquals,
})
