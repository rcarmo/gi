/**
 * 05-system-meters.spec.ts — Verify the system meters HUD.
 *
 * Tests that the metrics endpoint returns valid data and that the HUD
 * component renders in the web UI.
 */
import { test, expect } from '@playwright/test';
import { BASE_URL, waitForAppShell, apiGet } from './helpers';

test.describe('System meters', () => {

  test('metrics endpoint returns CPU and RAM data', async ({ request }) => {
    const metrics = await apiGet(request, '/api/system-metrics');
    expect(typeof metrics.cpu_percent).toBe('number');
    expect(typeof metrics.ram_percent).toBe('number');
    expect(metrics.ram_percent).toBeGreaterThan(0);
    expect(Array.isArray(metrics.cpu_series)).toBeTruthy();
    expect(Array.isArray(metrics.ram_series)).toBeTruthy();
  });

  test('metrics endpoint returns process memory data', async ({ request }) => {
    const metrics = await apiGet(request, '/api/system-metrics');
    expect(metrics.process_memory).toBeDefined();
    expect(metrics.process_memory.rss_bytes).toBeGreaterThan(0);
    expect(metrics.process_memory.heap_used_bytes).toBeGreaterThan(0);
  });

  test('metrics endpoint returns swap data', async ({ request }) => {
    const metrics = await apiGet(request, '/api/system-metrics');
    // swap_percent can be null or a number
    expect(
      metrics.swap_percent === null || typeof metrics.swap_percent === 'number'
    ).toBeTruthy();
  });

  test('metrics endpoint returns sample_interval_ms matching Piclaw (2000)', async ({ request }) => {
    const metrics = await apiGet(request, '/api/system-metrics');
    expect(metrics.sample_interval_ms).toBe(2000);
  });

  test('second metrics call shows CPU delta', async ({ request }) => {
    // First call primes the CPU delta
    await apiGet(request, '/api/system-metrics');
    await new Promise(r => setTimeout(r, 1000));
    const m2 = await apiGet(request, '/api/system-metrics');
    // After two samples, series should have 2 entries
    expect(m2.cpu_series.length).toBeGreaterThanOrEqual(2);
  });

  test('Piclaw-compatible endpoint also works', async ({ request }) => {
    const metrics = await apiGet(request, '/agent/system-metrics');
    expect(typeof metrics.cpu_percent).toBe('number');
    expect(typeof metrics.ram_percent).toBe('number');
  });

  test('workbench polls live meters and moves them from the desktop rail to the phone status bar', async ({ page }) => {
    const samples: Array<{ cpu_percent: number; ram_percent: number }> = [];
    page.on('response', async response => {
      if (response.ok() && new URL(response.url()).pathname === '/api/system-metrics') {
        samples.push(await response.json());
      }
    });
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(BASE_URL);
    await waitForAppShell(page);
    const sidebar = page.locator('.workbench-sidebar-footer');
    const statusbar = page.getByRole('contentinfo', { name: 'Status bar' });
    const meters = (scope: typeof sidebar) => scope.getByRole('group', { name: 'System meters' });
    await expect(meters(sidebar).locator('.system-meters-row.cpu')).toContainText(/CPU.*%/);
    await expect(meters(sidebar).locator('.system-meters-row.ram')).toContainText(/RAM.*%/);
    await expect(meters(statusbar)).toHaveCount(0);
    await expect.poll(() => samples.length).toBeGreaterThanOrEqual(2);
    expect(samples.every(s => s.cpu_percent >= 0 && s.cpu_percent <= 100 && s.ram_percent > 0 && s.ram_percent <= 100)).toBe(true);

    await page.getByRole('button', { name: 'System meters', exact: true }).click();
    await expect(meters(sidebar)).toHaveCount(0);
    await page.getByRole('button', { name: 'System meters', exact: true }).click();
    await expect(meters(sidebar)).toBeVisible();

    await page.setViewportSize({ width: 390, height: 844 });
    await expect(meters(sidebar)).toHaveCount(0);
    await expect(meters(statusbar)).toContainText(/CPU.*RAM/);
    await page.getByRole('button', { name: 'Menu', exact: true }).click();
    const toggle = page.getByRole('menuitemcheckbox', { name: 'System meters' });
    await expect(toggle).toHaveAttribute('aria-checked', 'true');
    await toggle.click();
    await expect(meters(statusbar)).toHaveCount(0);
  });
});
