import { defineConfig } from '@playwright/test';
const baseURL = 'http://127.0.0.1:4186';
export default defineConfig({
  testDir: 'tests',
  outputDir: 'test-results',
  workers: 1,
  use: {
    locale: 'de-DE',
    baseURL,
    launchOptions: { executablePath: process.env.CHROMIUM_PATH },
  },
  webServer: [
    {
      command: 'node tests/server.mjs',
      url: 'http://127.0.0.1:4187/api/health',
    },
    {
      command: 'node server.mjs',
      url: baseURL,
      env: {
        HOST: '127.0.0.1',
        PORT: '4186',
        ORIGIN: baseURL,
        API_ORIGIN: 'http://127.0.0.1:4187',
      },
    },
  ],
});
