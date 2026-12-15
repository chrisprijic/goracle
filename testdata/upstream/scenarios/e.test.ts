import { oracleProperty, pass } from '@tanstack/oracles'
import { law, owns } from './common.ts'

let calls = 0

oracleProperty({
  id: 'E',
  law,
  owns,
  histories: [1, 2, 3],
  model: () => 0,
  driver: (h, observe) => {
    observe('a', h)
    observe('id', ++calls)
  },
  check: () => pass,
})
