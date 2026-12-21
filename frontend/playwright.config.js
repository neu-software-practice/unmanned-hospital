import { defineConfig } from '@playwright/test'
export default defineConfig({
  testMatch: '**/*.spec.js',
  workers: 1,
  timeout: 60000,
  expect: { timeout: 8500 },
  use: { baseURL: 'http://127.0.0.1:5191', screenshot: 'only-on-failure' },
  webServer: {
    command: 'npm run demo -- --port 5191 --strictPort',
    url: 'http://127.0.0.1:5191/patient/login',
  },
})
