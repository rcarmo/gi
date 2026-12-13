import { resolve } from 'node:path';
import { defineConfig, devices } from '@playwright/test';

if (!process.env.GI_TEST_RUN_ROOT) throw new Error('Run the visual checks with make test-web-v4-visual');

export default defineConfig({
  testDir: './tests/web-v4-visual',
  timeout: 30_000,
  expect: { timeout: 5_000 },
  fullyParallel: false,
  workers: 1,
  reporter: [['list']],
  outputDir: resolve(process.env.GI_TEST_RUN_ROOT, 'results', 'web-v4-visual'),
  snapshotPathTemplate: '{testDir}/snapshots/{projectName}/{arg}{ext}',
  use: {
    baseURL: process.env.GI_TEST_URL,
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
  },
  projects: [{ name: 'chromium', use: devices['Desktop Chrome'] }],
});
