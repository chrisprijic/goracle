import { oracleProperty, pass, violation } from '@tanstack/oracles'
import { law, owns } from './common.ts'

oracleProperty({
  id: 'B',
  law,
  owns,
  histories: [1],
  model: () => [1, 2],
  driver: (_, observe) => {
    observe('a', 1)
    throw new Error('REAL DRIVER ERROR: db closed')
  },
  check: (_, trace) => (trace[1]!.value === 2 ? pass : violation('b', 'd')),
})
