import { test, expect } from '../fixtures';
import { menu, openWorkspace, pane } from '../workspace';
import type { Page } from '@playwright/test';

type Sel = (k: string) => string;
const settings = (page: Page) => page.getByRole('region', { name: 'Settings', exact: true });
const settingsTab = (page: Page) => page.locator('.tab-strip').getByRole('tab').filter({ hasText: /^Settings$/ });
const nav = (page: Page, _sel: Sel, name: string) => settings(page).getByRole('navigation', { name: 'Settings sections' }).getByRole('button', { name, exact: true });
const closeSettings = (page: Page) => page.getByRole('button', { name: 'Close Settings', exact: true }).click();

/** The Settings shortcut, pressed with focus on the page rather than in a text field. */
async function pressShortcut(page: Page) {
  await page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur());
  await page.keyboard.press('Control+Comma');
}

async function openSettings(page: Page, sel: Sel, via: 'shortcut' | 'menu' = 'shortcut') {
  if (via === 'menu') {
    await menu(page).click();
    await page.getByRole('menuitem', { name: /^settings…?$/i }).click();
  } else {
    // The shortcut is live once the shell has started; press again only if nothing opened.
    await expect(page.locator(sel('composeInput'))).toBeVisible();
    for (let i = 0; i < 3 && !(await settings(page).count()); i++) {
      await pressShortcut(page);
      await settings(page).waitFor({ timeout: 2_000 }).catch(() => {});
    }
  }
  await expect(settings(page)).toBeVisible();
  // Let any opening animation finish before measuring.
  let last = '';
  await expect.poll(async () => { const b = JSON.stringify(await settings(page).boundingBox()); const same = b === last; last = b; return same; }, { intervals: [150] }).toBe(true);
}
test('@ux-settings-001 Open Settings from the menu and shortcut without changing the current draft', async ({ page, runtime, sel }) => {
  const session = await runtime.newSession();
  await page.goto(session.url);
  const composer = page.locator(sel('composeInput'));
  await composer.fill('Retained workbench draft');
  const before = page.url();
  const prompts: string[] = [];
  page.on('request', request => {
    if (request.method() === 'POST' && new URL(request.url()).pathname.endsWith('/prompt')) prompts.push(request.url());
  });
  for (const via of ['shortcut', 'menu'] as const) {
    await openSettings(page, sel, via);
    await expect(settingsTab(page)).toHaveCount(1);
    await expect(settingsTab(page)).toHaveAttribute('aria-selected', 'true');
    await closeSettings(page);
    await expect(settings(page)).toHaveCount(0);
    await expect(composer).toBeFocused();
    await expect(composer).toHaveValue('Retained workbench draft');
    expect(page.url()).toBe(before);
  }
  expect(prompts).toEqual([]);
});

for (const [id, name] of [
  ['@ux-settings-002', 'Cold-open Settings shows a shell immediately and then resolves General'],
  ['@ux-settings-dialog-003', 'Settings shows loading shell then content'],
] as const) test(`${id} ${name}`, async ({ page, runtime, sel }) => {
  await page.goto((await runtime.newSession()).url);
  await expect(page.locator(sel('composeInput'))).toBeVisible();
  const t0 = Date.now();
  await openSettings(page, sel);
  // Something is drawn at once (the v4 Settings region), and General is the section that resolves first.
  expect(Date.now() - t0).toBeLessThan(2_000);
  await expect(nav(page, sel, 'General')).toBeVisible({ timeout: 2_000 });
  await expect(nav(page, sel, 'General')).toHaveClass(/\bactive\b/, { timeout: 2_000 });
});

for (const [id, name] of [
  ['@ux-settings-003', 'General is preloaded and other built-in sections lazy-load on first visit'],
  ['@ux-settings-dialog-005', 'Non-General panes load only on click'],
] as const) test(`${id} ${name}`, async ({ page, runtime, sel }) => {
  await page.goto((await runtime.newSession()).url);
  await openSettings(page, sel);
  // Unvisited sections render nothing yet; Models renders when chosen, and again at once when revisited.
  const models = settings(page).getByPlaceholder(/models/i);
  await expect(models).toHaveCount(0);
  await nav(page, sel, 'Models').click();
  await expect(models).toBeVisible({ timeout: 5_000 });
  await nav(page, sel, 'General').click();
  await expect(models).toHaveCount(0);
  const t0 = Date.now();
  await nav(page, sel, 'Models').click();
  await expect(models).toBeVisible();
  expect(Date.now() - t0).toBeLessThan(2_500);
});

test('@ux-settings-004 Searchable sections focus the header filter and responsive widths change layout classes only', async ({ page, runtime, sel }) => {
  await page.goto((await runtime.newSession()).url);
  await openSettings(page, sel);
  await nav(page, sel, 'Models').click();
  const filter = settings(page).getByPlaceholder(/models/i);
  await expect(filter).toBeFocused();
  // Narrower windows change the layout, not the behaviour: the filter still filters.
  for (const width of [700, 420]) {
    await page.setViewportSize({ width, height: 800 });
    await expect(filter).toBeVisible();
    await filter.fill('fixture-2');
    await expect(settings(page).getByText(/fixture-2/).first()).toBeVisible();
    await expect(settings(page).getByText(/fixture-1(?!\d)/)).toHaveCount(0);
    await filter.fill('');
  }
});

test('@ux-settings-dialog-001 Rapid shortcut presses open exactly one Settings tab', async ({ page, runtime, sel }) => {
  await page.goto((await runtime.newSession()).url);
  await expect(page.locator(sel('composeInput'))).toBeVisible();
  await page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur());
  for (let i = 0; i < 3; i++) await page.keyboard.press('Control+Comma');
  await expect(settings(page)).toBeVisible();
  await page.waitForTimeout(800);
  await expect(settings(page)).toHaveCount(1);
  await expect(settingsTab(page)).toHaveCount(1);
});

test('@ux-settings-dialog-002 Second settings open is instant', async ({ page, runtime, sel }) => {
  await page.goto((await runtime.newSession()).url);
  await openSettings(page, sel);
  await expect(nav(page, sel, 'General')).toBeVisible();
  await closeSettings(page);
  await expect(settings(page)).toHaveCount(0);
  const t0 = Date.now();
  await openSettings(page, sel);
  await expect(nav(page, sel, 'General')).toBeVisible();
  expect(Date.now() - t0).toBeLessThan(1_000);
});

test('@ux-settings-dialog-004 User can type a number in stepper fields', async ({ page, runtime, sel }) => {
  await page.goto((await runtime.newSession()).url);
  await openSettings(page, sel);
  // The first section that has a numeric field.
  let field = null;
  for (const item of await settings(page).locator('nav').getByRole('button').all()) {
    await item.click();
    await page.waitForTimeout(300);
    // An enabled numeric field whose range admits the value typed below.
    const fields = settings(page).locator('input[type=number]:enabled, [role=spinbutton]:not([aria-disabled=true])').filter({ visible: true });
    const fits = await fields.evaluateAll(es => es.map(e => { const max = e.getAttribute('max') ?? e.getAttribute('aria-valuemax'); return !max || Number(max) >= 128000; }));
    const i = fits.indexOf(true);
    if (i >= 0) { field = fields.nth(i); break; }
  }
  expect(field, 'a settings pane with a numeric field').not.toBeNull();
  const original = await field!.inputValue();
  await field!.click();
  await field!.fill('');
  await page.keyboard.type('128000');
  await expect(field!).toHaveValue('128000');
  // Put the setting back as it was.
  await field!.fill(original);
  await expect(field!).toHaveValue(original);
  await page.keyboard.press('Tab');
  await page.waitForTimeout(1000);
  await closeSettings(page);
});

test.describe('workbench placement', () => {
  test.beforeEach(async ({ page, runtime }) => {
    await page.goto((await runtime.newSession()).url);
  });

  test('@ux-settings-layering-001 Settings occupies a work tab without a modal backdrop', async ({ page, sel }) => {
    await openSettings(page, sel);
    await expect(settingsTab(page)).toHaveAttribute('aria-selected', 'true');
    await expect(page.locator('.editor-pane-host').getByRole('region', { name: 'Settings', exact: true })).toBeVisible();
    await expect(page.locator('.settings-dialog-backdrop, [role=dialog][aria-modal=true]')).toHaveCount(0);
    expect(await page.locator('#app').evaluate(element => element.inert)).toBe(false);
  });

  test('@ux-settings-layering-002 Settings fits within the workbench viewport', async ({ page, sel }) => {
    await openSettings(page, sel);
    const box = (await settings(page).boundingBox())!, vp = page.viewportSize()!;
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.y).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(vp.width + 1);
    expect(box.y + box.height).toBeLessThanOrEqual(vp.height + 1);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(vp.width);
    await expect(nav(page, sel, 'General')).toBeVisible();
  });

  test('@ux-settings-layering-003 Settings survives switching between work tabs', async ({ page, sel }) => {
    await menu(page).click();
    await page.getByRole('menuitem', { name: 'Plan', exact: true }).click();
    await expect(page.locator('.plan-pane')).toBeVisible();
    await openSettings(page, sel);
    await nav(page, sel, 'Appearance').click();
    const plan = page.locator('.tab-strip').getByRole('tab').filter({ hasText: /^Plan$/ });
    await plan.click();
    await expect(settings(page)).toBeHidden();
    await settingsTab(page).click();
    await expect(settings(page)).toBeVisible();
    await expect(nav(page, sel, 'Appearance')).toHaveClass(/active/);
    await closeSettings(page);
    await expect(page.locator('.plan-pane')).toBeVisible();
  });

  test('@ux-settings-layering-004 Explorer remains available after closing Settings', async ({ page, sel }) => {
    await openSettings(page, sel);
    await closeSettings(page);
    await expect(settingsTab(page)).toHaveCount(0);
    await openWorkspace(page);
    await expect(pane(page).getByRole('button', { name: 'Refresh tree', exact: true })).toBeEnabled();
    await expect(pane(page).getByRole('tree')).toBeVisible();
  });
});

test.describe('core sections', () => {
  const section = async (page: Page, sel: Sel, name: string, reload = false) => {
    // beforeEach already navigates. Reload only for explicit persistence checks,
    // not a redundant second navigation immediately after the initial one.
    if (reload) await page.reload();
    await openSettings(page, sel);
    await nav(page, sel, name).click();
  };
  test.beforeEach(async ({ page, runtime }) => { await page.goto((await runtime.newSession()).url); });

  test('@ux-settings-016 Keyboard settings filters and edits shortcut bindings through the shared shortcut model', async ({ page, sel }) => {
    await section(page, sel, 'Keyboard');
    const d = settings(page);
    const filter = d.getByPlaceholder(/filter shortcuts/i);
    const rows = () => d.getByRole('button', { name: /^default$/i }).count();
    await expect.poll(rows).toBeGreaterThan(3);
    const all = await rows();
    await filter.fill('zen');
    await expect.poll(rows).toBeLessThan(all);
    await expect.poll(rows).toBeGreaterThan(0);
    await expect(d.getByRole('button', { name: /^reset all/i })).toBeVisible();
    // The zen row: its default binding is shown; a saved draft persists; Default restores it.
    const binding = d.locator('input[type=text]').filter({ visible: true }).first();
    const original = await binding.inputValue();
    expect(original).toMatch(/\w+\+\w+/);
    const save = d.getByRole('button', { name: /^save$/i }).first();
    try {
      await binding.fill('ctrl+alt+shift+9');
      await save.click();
      await closeSettings(page);
      await expect(settings(page)).toHaveCount(0);
      await section(page, sel, 'Keyboard', true);
      await settings(page).getByPlaceholder(/filter shortcuts/i).fill('zen');
      await expect(binding).toHaveValue('ctrl+alt+shift+9');
    } finally {
      await d.getByRole('button', { name: /^default$/i }).first().click();
      await expect(binding).toHaveValue(original);
      await save.click().catch(() => {});
    }
  });

  test('@ux-settings-018 Appearance settings apply theme preset, custom tint and output padding from one section', async ({ page, sel }) => {
    await section(page, sel, 'Appearance');
    const d = settings(page);
    const preset = d.getByRole('radio', { name: /^ristretto$/i });
    const byDefault = d.getByRole('radio', { name: /^default/i });
    await expect(preset).toBeVisible();
    const bg = () => page.evaluate(() => getComputedStyle(document.body).backgroundColor);
    try {
      // A preset row applies at once; so does going back to the default theme.
      const start = await bg();
      await preset.check();
      await expect.poll(bg).not.toBe(start);
      const presetBg = await bg();
      await byDefault.check();
      await expect.poll(bg).not.toBe(presetBg);
      const plain = await bg();
      // The default theme takes a custom tint, which can be cleared.
      const tint = d.locator('input[type=color]').first();
      await tint.evaluate((e: HTMLInputElement) => { e.value = '#cc3366'; e.dispatchEvent(new Event('input', { bubbles: true })); e.dispatchEvent(new Event('change', { bubbles: true })); });
      await expect.poll(bg).not.toBe(plain);
      await d.getByTitle(/clear tint/i).click();
      await expect.poll(bg).toBe(plain);
      // Output padding is a bounded number.
      const padding = d.locator('input[type=number]').first();
      const [min, max] = [await padding.getAttribute('min'), await padding.getAttribute('max')];
      expect(min).not.toBeNull();
      expect(max).not.toBeNull();
    } finally {
      if (await byDefault.isVisible().catch(() => false)) await byDefault.check().catch(() => {});
    }
  });

  test('@ux-settings-019 Save General changes after the debounce', async ({ page, sel }) => {
    await section(page, sel, 'General');
    const d = settings(page);
    const limit = d.getByLabel(/^upload limit/i);
    const original = await limit.inputValue();
    const writes: number[] = [];
    // Settings saves only (their body carries the upload limit); other background writes are ignored.
    page.on('request', r => { if (r.method() !== 'GET' && /upload/i.test(r.postData() ?? '')) writes.push(Date.now()); });
    try {
      // A change is saved once, after a pause, and reported as applied.
      const t0 = Date.now();
      await d.getByRole('button', { name: /^increase upload limit/i }).click();
      await page.waitForTimeout(400);
      expect(writes.length).toBe(0);
      await expect.poll(() => writes.length, { timeout: 5_000 }).toBe(1);
      expect(writes[0] - t0).toBeGreaterThanOrEqual(600);
      await expect(d.getByText(/applied|saved/i).first()).toBeVisible();
      await expect(limit).toHaveValue(String(Number(original) + 1));
      // A failed save is reported in Settings. (Only the settings save is failed: its body carries the upload limit.)
      let failed = false;
      await page.route('**/*', route => {
        const body = route.request().postData() ?? '';
        if (failed || route.request().method() === 'GET' || !/upload/i.test(body)) return route.fallback();
        failed = true;
        return route.fulfill({ status: 500, contentType: 'application/json', body: JSON.stringify({ error: 'settings save rejected' }) });
      });
      await d.getByRole('button', { name: /^decrease upload limit/i }).click();
      await expect.poll(() => failed, { timeout: 5_000 }).toBe(true);
      await expect(d.getByText(/error|failed|could not|rejected/i).first()).toBeVisible();
    } finally {
      await page.unrouteAll({ behavior: 'ignoreErrors' });
      if ((await limit.inputValue().catch(() => original)) !== original) {
        await limit.fill(original);
        await page.waitForTimeout(1500);
      }
    }
  });
});
