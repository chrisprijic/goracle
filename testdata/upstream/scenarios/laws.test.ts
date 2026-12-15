import fc from 'fast-check'
import { oracleProperty, pass, violation } from '@tanstack/oracles'
import { law, owns } from './common.ts'

const sorted = (xs: ReadonlyArray<number>) =>
  xs.every((x, i) => i === 0 || xs[i - 1]! <= x)

oracleProperty({
  id: 'LAWS',
  law,
  owns,
  histories: {
    arbitrary: fc.array(fc.integer({ min: 0, max: 999 }), { maxLength: 6 }),
    runs: 50,
    fixedSeeds: [1],
    bases: 1,
    constructed: [{ name: 'big first', enters: [], build: () => [950, 3, 1] }],
  },
  model: () => null,
  driver: (h, observe) => observe('list', h),
  check: (_, trace) => {
    const xs = trace[0]!.value as ReadonlyArray<number>
    if (xs.some((x) => x >= 900))
      return violation('list', 'an element is 900 or more', 'small')
    return sorted(xs) ? pass : violation('list', 'out of order', 'sorted')
  },
})
