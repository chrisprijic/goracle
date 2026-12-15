import { oracleProperty, pass } from '@tanstack/oracles'
import { law, owns } from './common.ts'

oracleProperty({
  id: 'H2',
  law,
  owns,
  histories: [1],
  model: () => 1,
  driver: (_, observe) => {
    observe('reach', 'x')
    observe('a', 1)
  },
  check: () => pass,
})
