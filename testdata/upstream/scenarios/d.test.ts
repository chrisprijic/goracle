import { oracleProperty, pass } from '@tanstack/oracles'
import { law, owns } from './common.ts'

oracleProperty({
  id: 'D',
  law,
  owns,
  timeout: 1000,
  histories: [0],
  model: (h) => h,
  driver: async (h, observe) => {
    observe('a', h)
    await new Promise(() => {})
  },
  check: () => pass,
})
