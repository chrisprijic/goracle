import { differs, oracleProperty, pass, violation } from '@tanstack/oracles'
import { law, owns } from './common.ts'

oracleProperty({
  id: 'REJ',
  law,
  owns,
  histories: [1, 2, 3],
  model: () => 1,
  driver: async (h, observe) => {
    observe('a', h)
    await Promise.resolve()
    throw new Error(`connection reset after ${h}`)
  },
  check: (_, trace, expected) =>
    trace[0]!.value === 3
      ? violation('b', 'b never came', 'l')
      : (differs('a', 'l', trace[0]!.value, expected) ?? pass),
})
