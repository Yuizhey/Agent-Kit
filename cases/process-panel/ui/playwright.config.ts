import { defineConfig } from '@playwright/test'

export default defineConfig({
  testDir: './tests',
  use: {
    browserName: 'chromium',
    trace: 'retain-on-failure',
  },
})
