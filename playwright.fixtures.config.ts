import { defineConfig } from './node_modules/@playwright/test/index.mjs';
import shared from './tests/web-fixtures/suite/playwright.config';
import { resolve } from 'node:path';

if (!process.env.GI_TEST_RUN_ROOT) throw new Error('Run fixture checks through the project Makefile');
const results = resolve(process.env.GI_TEST_RUN_ROOT, 'results', 'fixtures');
export default defineConfig({
  ...shared,
  testDir: process.env.GI_PROFILED_SPECS || resolve('tests/web-fixtures/suite/specs'),
  globalSetup: resolve('tests/web-fixtures/suite/global-setup.ts'),
  reporter: [['line'], ['json', { outputFile: resolve(results, 'results.json') }]],
  outputDir: resolve(results, 'artifacts'),
});
