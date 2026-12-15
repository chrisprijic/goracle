import { oracleProperty, pass } from '@tanstack/oracles'
import { law, owns } from './common.ts'

oracleProperty({
  id: 'B2',
  law,
  owns,
  histories: [1],
  model: (_, trace) => trace[1]!.value,
  driver: (_, observe) => {
    observe('a', 1)
    throw new Error('REAL DRIVER ERROR: db closed')
  },
  check: () => pass,
})
