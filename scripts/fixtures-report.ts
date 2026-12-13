// Keep Classic compliance reports in Gi's disposable verification run.
import { join } from 'node:path';

const run = process.env.GI_TEST_RUN_ROOT;
const root = process.env.PROJECT_TMP_ROOT;
if (!run || !root || !run.startsWith(root + '/runs/')) throw new Error('Use make fixtures-vibes-report');
process.env.FIXTURES_REPORT_ROOT = join(run, 'results', 'fixtures');
process.env.FIXTURES_RESULTS ||= join(process.env.FIXTURES_REPORT_ROOT, 'results.json');
await import('../tests/web-fixtures/suite/report.ts');
