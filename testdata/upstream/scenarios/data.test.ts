import { oracleProperty } from '@tanstack/oracles'
import { lastEquals, law, owns } from './common.ts'

oracleProperty({
  id: 'DATA',
  law,
  owns,
  histories: [1, 2],
  model: (h) => h,
  driver: (h, observe) => {
    try {
      observe('handle', h === 1 ? () => h : new Date(0))
    } catch {
      // A driver that swallows the refusal still fails the history.
    }
    observe('a', h)
  },
  check: lastEquals,
})
