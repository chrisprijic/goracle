import { oracleProperty } from '@tanstack/oracles'
import { lastEquals, law, owns } from './common.ts'

oracleProperty({
  id: 'H',
  law,
  owns,
  histories: { enumerated: [1], states: ['ok'] },
  model: () => 2,
  driver: (_, observe) => {
    observe('reach', 'ok')
    observe('reach', 'typo')
    observe('a', 1)
  },
  check: lastEquals,
})
