import { expect, test, type Locator, type Page } from '@playwright/test';

const ids = {
  main: process.env.GI_VISUAL_MAIN_SESSION || '',
  plan: process.env.GI_VISUAL_PLAN_SESSION || '',
  error: process.env.GI_VISUAL_ERROR_SESSION || '',
};

async function selectSession(page: Page, id: string) {
  const picker = page.getByRole('button', { name: /Manage sessions/ });
  await picker.click();
  await page.locator(`[data-testid="session-item"][id$="${encodeURIComponent('gi:' + id)}"]`).click();
  await expect(page.getByRole('button', { name: 'Send message' })).toBeVisible();
}

function stableMask(page: Page): Locator[] {
  return [page.locator('time, .plan-pane-status')];
}

const runtimeMetrics = {
  cpu_percent: 23, ram_percent: 48, cpu_series: [20, 32, 24, 23], ram_series: [47, 47, 48, 48],
};
const visualErrors = new WeakMap<Page, string[]>();

test.beforeEach(async ({ page }) => {
  const errors: string[] = [];
  visualErrors.set(page, errors);
  page.on('pageerror', error => errors.push(error.message));
  page.on('response', response => {
    if (response.status() >= 400 && ['script', 'stylesheet', 'font'].includes(response.request().resourceType())) {
      errors.push(`${response.status()} ${response.url()}`);
    }
  });
  await page.route('**/api/system-metrics', route => route.fulfill({ json: runtimeMetrics }));
  await page.route('**/api/runtime/config', async route => {
    const response = await route.fetch();
    await route.fulfill({ response, json: { ...await response.json(), workspace_root: '/fixture/workspace', version: 'visual-fixture' } });
  });
  // Keep relative timestamps steady without replacing browser timers.
  await page.clock.setFixedTime(new Date());
});

test.afterEach(({ page }) => {
  expect(visualErrors.get(page)).toEqual([]);
});

async function openMain(page: Page) {
  await page.goto('/');
  await selectSession(page, ids.main);
}

test('desktop workbench shell and populated tool timeline', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await openMain(page);

  await expect(page.locator('.workbench-sidebar')).toBeVisible();
  await expect(page.locator('.workbench-statusbar')).toBeVisible();
  await expect(page.getByRole('tab', { name: 'Sessions', exact: true })).toBeVisible();
  await expect(page.getByRole('tab', { name: 'Explorer', exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Plan', exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Settings', exact: true })).toBeVisible();
  await expect(page.getByText('The workbench is ready.')).toBeVisible();
  await expect(page.getByText('Durable tool answer.')).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBeTruthy();

  await expect(page).toHaveScreenshot('workbench-populated.png', { mask: stableMask(page), maxDiffPixels: 800 });
});

test('workspace, plan and settings occupy the v4 work area', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/');
  await selectSession(page, ids.plan);

  await page.getByRole('tab', { name: 'Explorer', exact: true }).click();
  const explorer = page.getByRole('tabpanel', { name: 'Explorer' });
  await expect(explorer.getByText('README.md', { exact: true })).toBeVisible();
  await expect(page.locator('.post')).toHaveCount(0);
  await expect(page).toHaveScreenshot('workbench-explorer.png', { mask: stableMask(page), maxDiffPixels: 800 });

  const draft = page.locator('.compose-box textarea');
  await draft.fill('Draft survives switching tabs');

  await page.getByRole('button', { name: 'Plan', exact: true }).click();
  const plan = page.locator('.plan-pane');
  await plan.getByRole('button', { name: 'Edit', exact: true }).click();
  await plan.getByRole('textbox', { name: 'Plan Markdown' }).fill('- [x] Open the workbench\n- [ ] Review the fixture');
  await plan.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(plan.getByText('Review the fixture', { exact: true })).toBeVisible();
  await expect(plan.getByRole('meter', { name: 'Plan progress' })).toHaveAttribute('aria-valuenow', '50');
  await expect(page).toHaveScreenshot('workbench-plan.png', { mask: stableMask(page), maxDiffPixels: 800 });

  await page.getByRole('button', { name: 'Menu', exact: true }).click();
  await page.getByRole('menuitem', { name: 'Settings…', exact: true }).click();
  const settings = page.getByRole('region', { name: 'Settings', exact: true });
  await expect(settings).toBeVisible();
  await expect(page.locator('.settings-dialog-backdrop')).toHaveCount(0);
  await expect(page.getByRole('button', { name: /Attach open file: piclaw:\/\// })).toHaveCount(0);
  await expect(page).toHaveScreenshot('workbench-settings.png', { mask: stableMask(page), maxDiffPixels: 800 });
  await settings.getByRole('button', { name: 'Appearance' }).click();
  await expect(settings.getByRole('radio', { name: 'Monokai Original' })).toBeVisible();
  await page.getByRole('button', { name: 'Close Settings', exact: true }).click();
  await page.getByRole('button', { name: 'Close Plan', exact: true }).click();
  await expect(draft).toHaveValue('Draft survives switching tabs');

  await explorer.getByRole('treeitem', { name: 'README.md', exact: true }).click();
  await expect(page.locator('.cm-editor')).toContainText('Fixture workspace');
  await expect(page.getByRole('button', { name: 'Attach open file: README.md' })).toBeEnabled();
  await expect(draft).toHaveValue('Draft survives switching tabs');
});

test('failed turn remains a timeline state without opening unsupported UI', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/');
  await selectSession(page, ids.error);
  await expect(page.getByText('failed', { exact: true }).first()).toBeVisible();
  await expect(page.locator('.settings-dialog, .a2ui-surface, .allowances-panel')).toHaveCount(0);
  await expect(page).toHaveScreenshot('workbench-failed-turn.png', { mask: stableMask(page), maxDiffPixels: 800 });
});

test('mobile workbench drawer, menu and composer have no horizontal overflow', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/');
  await selectSession(page, ids.main);

  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBeTruthy();
  await expect(page.locator('.compose-box')).toBeVisible();
  await expect(page.locator('.workbench-statusbar')).toBeVisible();
  await expect(page).toHaveScreenshot('workbench-mobile.png', { mask: stableMask(page), maxDiffPixels: 800 });
  const menu = page.getByRole('button', { name: 'Menu', exact: true });
  await menu.click();
  await expect(page.getByRole('menuitemcheckbox', { name: /Sessions/ })).toBeVisible();
  const explorer = page.getByRole('menuitemcheckbox', { name: /Explorer/ });
  await expect(explorer).toBeVisible();
  await expect(page).toHaveScreenshot('workbench-mobile-menu.png', { mask: stableMask(page), maxDiffPixels: 800 });
  await explorer.click();
  await expect(page.getByRole('tabpanel', { name: 'Explorer' })).toBeVisible();
});

test('provider allowances render independently of resource meters and can be refreshed', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.emulateMedia({ colorScheme: 'light' });
  await page.clock.setFixedTime(new Date('2026-12-01T00:00:00Z'));
  await page.route('**/api/system-metrics', route => route.fulfill({ json: {
    ...runtimeMetrics, io_pressure_some_percent: 5, io_pressure_full_percent: 1,
    io_pressure_some_series: [1, 2, 4, 5], io_pressure_full_series: [0, 0.2, 0.8, 1],
  } }));
  await page.route('**/api/auth/status', async route => {
    const response = await route.fetch();
    await route.fulfill({ response, json: { ...await response.json(), enrolled: true, authenticated: true, setup_available: false } });
  });
  await page.route('**/agent/subscription-allowances?*', route => route.fulfill({ json: {
    accounts: [{ provider: 'openai', stale: false, error: null, usage: {
      plan: 'Plus', checkedAt: '2026-12-01T00:00:00Z', allowed: true, limitReached: false,
      windows: [{ limitName: 'Codex', meteredFeature: null, kind: 'primary', usedPercent: 42, durationSeconds: 18000, resetsAt: '2026-12-01T03:00:00Z' }],
    } }],
  } }));
  await page.goto('/');
  const panel = page.getByRole('region', { name: 'Allowances', exact: true });
  const toggle = page.getByRole('button', { name: /^Subscription allowances\./ });
  await expect(panel).toBeVisible();
  await expect(panel).toContainText('42%');
  await expect(page.getByRole('group', { name: 'System meters' })).toBeVisible();
  await expectWorkbenchColors(page);
  await expect(panel).toHaveScreenshot('provider-allowances.png', { maxDiffPixels: 150 });
  const refresh = page.waitForRequest(request => request.url().includes('/agent/subscription-allowances?') && new URL(request.url()).searchParams.get('refresh') === '1');
  await panel.getByRole('button', { name: 'Refresh allowances' }).click();
  await refresh;
  await toggle.click();
  await expect(panel).toHaveCount(0);
  await expect(page.getByRole('group', { name: 'System meters' })).toBeVisible();
  await toggle.click();
  await expect(panel).toContainText('42%');

  await page.evaluate(() => localStorage.setItem('gi_browser_appearance_v1', JSON.stringify({
    version: 1, theme: 'monokai', tint: '', outputPad: 0,
  })));
  await page.reload();
  await expect(page.locator('html')).toHaveAttribute('data-color-theme', 'monokai');
  await expect(panel).toContainText('42%');
  await expectWorkbenchColors(page);
  await expect(page.locator('.workbench-sidebar-footer')).toHaveScreenshot('provider-allowances-dark.png', { maxDiffPixels: 150 });
});

async function expectWorkbenchColors(page: Page) {
  const bar = page.locator('.allowance-bar').first();
  const ring = page.locator('.allowances-panel .allowance-ring').first();
  await expect(bar).toHaveCSS('background-image', /linear-gradient/);
  await expect.poll(() => ring.evaluate(el => getComputedStyle(el, '::before').backgroundImage)).toMatch(/conic-gradient/);
  await expect(page.locator('.system-meters-spark .io-pressure-full')).not.toHaveCSS('stroke-dasharray', 'none');

  const checks = await page.evaluate(() => {
    function luminance(color: string) {
      const values = color.match(/[\d.]+/g) ?? [];
      if (values.length < 3) throw new Error(`Not an RGB color: ${color}`);
      const [r, g, b] = values.slice(0, 3).map(v => {
        const n = Number(v) / 255;
        return n <= 0.04045 ? n / 12.92 : ((n + 0.055) / 1.055) ** 2.4;
      });
      return 0.2126 * r + 0.7152 * g + 0.0722 * b;
    }
    function ratio(a: string, b: string) {
      const x = luminance(a), y = luminance(b);
      return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
    }
    const panel = document.querySelector('.allowances-panel')!;
    const surface = getComputedStyle(panel).backgroundColor;
    const text = [...panel.querySelectorAll('.allowances-legend span')].map(el => ratio(getComputedStyle(el).color, surface));
    const strokes = [...document.querySelectorAll('.workbench-sidebar-footer .system-meters-spark path')]
      .map(el => ratio(getComputedStyle(el).stroke, surface));
    return { text, strokes };
  });
  expect(checks.text).toHaveLength(2);
  expect(Math.min(...checks.text)).toBeGreaterThanOrEqual(4.5);
  expect(checks.strokes.length).toBeGreaterThanOrEqual(4);
  expect(Math.min(...checks.strokes)).toBeGreaterThanOrEqual(3);
}
