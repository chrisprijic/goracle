import { fileURLToPath } from 'node:url'
import { defineConfig } from 'vitest/config'

export default defineConfig({
  resolve: {
    alias: {
      '@tanstack/oracles': fileURLToPath(
        new URL('./upstream/packages/oracles/src/index.ts', import.meta.url),
      ),
    },
  },
  test: {
    include: ['scenarios/*.test.ts'],
    setupFiles: ['./setup.ts'],
  },
})
