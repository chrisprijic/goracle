import fc from 'fast-check'
import { oracleProperty } from '@tanstack/oracles'
import { lastEquals, law, owns, seeds } from './common.ts'

const zeroOnly = (id: string, fixedSeeds: ReadonlyArray<number>) =>
  oracleProperty({
    id,
    law,
    owns,
    histories: {
      arbitrary: fc.integer({ min: 0, max: 1_000_000 }),
      runs: 100,
      fixedSeeds,
    },
    model: (h: number) => h > 0,
    driver: (_, observe) => observe('a', true),
    check: lastEquals,
  })

zeroOnly('C0', seeds(10))
zeroOnly('C0 share', seeds(1000))
