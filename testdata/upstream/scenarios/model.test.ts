import fc from 'fast-check'
import { oracleProperty } from '@tanstack/oracles'
import { lastEquals, law, owns } from './common.ts'

oracleProperty({
  id: 'MODEL',
  law,
  owns,
  histories: {
    arbitrary: fc.integer({ min: 0, max: 1000 }),
    runs: 50,
    fixedSeeds: [1],
  },
  model: (h: number) => {
    if (h >= 500) throw new Error(`model cannot take ${h}`)
    return true
  },
  driver: (h: number, observe) => {
    if (h >= 10 && h < 500) throw new Error(`driver cannot take ${h}`)
    observe('a', true)
  },
  check: lastEquals,
})

oracleProperty({
  id: 'MODEL resolve',
  law,
  owns,
  histories: [1],
  resolve: (): number => {
    throw new Error('resolve cannot take 1')
  },
  model: () => true,
  driver: (_, observe) => observe('a', true),
  check: lastEquals,
})
