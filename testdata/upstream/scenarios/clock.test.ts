import { vi } from 'vitest'
import {
  differs,
  oracleProperty,
  pass,
  scheduleFrom,
  useOracleClock,
} from '@tanstack/oracles'
import { lastEquals, law, owns } from './common.ts'

/** Sets a timer that sets another at once: work that never goes quiet. */
const spin = () => {
  setTimeout(spin, 0)
}

oracleProperty({
  id: 'CLOCK',
  law,
  owns,
  histories: [0, 1, 2, 3, 4],
  model: () => 1,
  driver: async (h, observe) => {
    const clock = useOracleClock({ maxTimers: 100 })
    try {
      if (h === 0) {
        const later = new Promise((resolve) => setTimeout(resolve, 10))
        await vi.advanceTimersByTimeAsync(10)
        await later
        observe('a', 1)
        return
      }
      observe('a', h === 2 ? 2 : 1)
      spin()
      await vi.advanceTimersByTimeAsync(1000)
      if (h === 3) observe('a', 2)
      if (h === 4) throw new Error('driver failed after the spin')
    } finally {
      clock.release()
    }
  },
  check: lastEquals,
})

const orders = [
  { choices: [], order: ['write 1', 'write 2', 'read'] },
  { choices: [1, 0], order: ['read', 'write 1', 'write 2'] },
  { choices: [0, 1, 5], order: ['write 1', 'read', 'write 2'] },
]

oracleProperty({
  id: 'CLOCK schedule',
  law,
  owns,
  histories: [0, 1, 2],
  model: (h) => orders[h]!.order,
  driver: async (h, observe) => {
    const s = scheduleFrom(orders[h]!.choices)
    let value = 0
    void s.schedule(undefined, 'write 1').then(() => (value = 1))
    void s.schedule(undefined, 'write 2').then(() => (value = 2))
    void s.schedule(undefined, 'read').then(() => observe('a', value))
    await s.waitIdle()
    observe('order', s.released())
  },
  check: (_, trace, expected) =>
    differs('order', 'order', trace.at(-1)?.value, expected) ??
    differs('a', 'l', trace[0]?.value, 2) ??
    pass,
})
