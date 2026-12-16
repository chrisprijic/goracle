import fc from 'fast-check'
import { differs, oracleProperty, pass } from '@tanstack/oracles'
import { law, owns, seeds } from './common.ts'

oracleProperty({
  id: 'K',
  law,
  owns,
  histories: {
    arbitrary: fc.array(fc.integer({ min: 0, max: 199 }), {
      minLength: 1,
      maxLength: 20,
    }),
    runs: 50,
    fixedSeeds: seeds(6),
  },
  model: () => true,
  driver: (h, observe) => h.forEach((x, i) => observe(`step ${i}`, x < 100)),
  check: (_, trace, expected) => {
    for (const { checkpoint, value } of trace) {
      const broken = differs(checkpoint, 'l', value, expected)
      if (broken) return broken
    }
    return pass
  },
})
