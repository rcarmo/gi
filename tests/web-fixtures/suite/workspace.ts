/**
 * Workspace and editor helpers shared by specs. Files are created through the UI under fresh names and removed through
 * the UI again, so specs leave the runtime's workspace as they found it.
 */
import { expect } from '@playwright/test';
import { chromium } from '@playwright/test';
import type { Browser, Locator, Page } from '@playwright/test';

export const menu = (page: Page) => page.getByRole('button', { name: /^menu$|workspace menu/i }).first();
export const pane = (page: Page) => page.getByRole('tabpanel', { name: 'Explorer', exact: true }).locator('.workspace-sidebar').first();
export const tabs = (page: Page) => page.locator('.tab-strip[role=tablist]');
const esc = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
/** The editor tab for a file name. */
export const tab = (page: Page, name: string) =>
  // The name may carry a state label (e.g. "Pinned"); review views ("Review · name") are not editor tabs.
  tabs(page).getByRole('tab', { name: new RegExp(`(?:^|\\s)${esc(name)}(?![\\w.-])`) }).filter({ hasNotText: /^review\b/i });
/** A tab's close control; while the tab has unsaved changes it reports that instead. */
export const closeControl = (page: Page, name: string) => tab(page, name).getByRole('button');

const explorerTab = (page: Page) => page.getByRole('tab', { name: 'Explorer', exact: true });
const toggleExplorerView = (page: Page) => page.evaluate(() =>
  window.dispatchEvent(new CustomEvent('piclaw:workbench-command', { detail: { command: 'view', view: 'explorer' } })));

/** Open the native v4 Explorer side bar unless it is already visible. */
export async function openWorkspace(page: Page) {
  if (await pane(page).isVisible()) return;
  if (await explorerTab(page).isVisible()) await explorerTab(page).click();
  else {
    // Compact layouts use the same native workbench command as the global
    // menu; wait for the shell's command listener before requesting the view.
    await expect(page.getByTestId('hamburger')).toHaveCount(1);
    await page.evaluate(() => new Promise<void>(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))));
    await toggleExplorerView(page);
  }
  await expect(pane(page)).toBeVisible();
}

export async function previewPath(page: Page) {
  const selected = pane(page).getByRole('treeitem', { selected: true }).first();
  return selected.getAttribute('data-item-path').catch(() => null).then(path => path ?? '');
}

/** The tree row for a name, ignoring the selected file's preview (which repeats the name). */
export async function treeRow(page: Page, name: string) {
  // Upload selects a preview before its metadata/body arrives. Never infer
  // tree membership from preview text or its asynchronously rendered path.
  const match = pane(page).locator('.workspace-tree').getByText(name, { exact: true }).first();
  return await match.count() ? match : null;
}

/** Create an untitled file and return the new selected tree path. */
export async function newFile(page: Page) {
  await openWorkspace(page);
  const before = new Set(await pane(page).getByRole('treeitem').evaluateAll(rows => rows.map(row => row.getAttribute('data-item-path'))));
  await pane(page).getByRole('button', { name: 'New file', exact: true }).click();
  let created = '';
  await expect.poll(async () => {
    created = await previewPath(page);
    return created !== '' && !before.has(created);
  }).toBe(true);
  return created;
}

/** Runtimes may keep one hidden editor per inactive tab: the visible one is the active tab's. */
export const editorText = (page: Page, sel: (k: string) => string) => page.locator(sel('editorText')).filter({ visible: true }).first();

/** Names of files the suite creates by upload: unique per call, recognisable for cleanup. */
export const fixtureName = () => `fx-${Math.random().toString(16).slice(2, 10)}.md`;
const FIXTURE_FILE = /\bfx-[0-9a-f]{8}\.md\b/g;

/** Upload `name` holding `content` through a page's workspace pane ("Upload files to this folder"). */
async function uploadThrough(page: Page, name: string, content: string) {
  await openWorkspace(page);
  // The pane's file input behind its (hover-revealed) "Upload files to this folder" actions, given a file as if picked.
  await pane(page).locator('input[type=file]').first().evaluate((input, [n, text]) => {
    const files = new DataTransfer();
    files.items.add(new File([text], n, { type: 'text/markdown' }));
    (input as HTMLInputElement).files = files.files;
    input.dispatchEvent(new Event('change', { bubbles: true }));
  }, [name, content]);
  // A root entry can stay unlisted until the tree is refreshed (rcarmo/piclaw#1520).
  await expect.poll(async () => {
    if (await treeRow(page, name)) return true;
    await pane(page).getByRole('button', { name: /^refresh tree$/i }).click();
    return false;
  }, { message: `uploaded ${name}` }).toBe(true);
}

let helper: Browser | null = null;
/**
 * Upload a file with `content` to the workspace root. Returns its name. Setup only: Playwright's WebKit on Linux sends
 * file uploads without their bytes, so WebKit tests upload through a helper Chromium page in the same session.
 */
export async function uploadFile(page: Page, content: string, name = fixtureName()) {
  if (page.context().browser()?.browserType().name() !== 'webkit') {
    await uploadThrough(page, name, content);
    return name;
  }
  helper ??= await chromium.launch();
  const context = await helper.newContext({ storageState: await page.context().storageState() });
  try {
    const other = await context.newPage();
    await other.goto(page.url());
    await uploadThrough(other, name, content);
  } finally {
    await context.close();
  }
  return name;
}

/**
 * Create a file (by upload) holding `content` and open it in an editor tab. `onCreated` receives the name as soon as
 * the file exists, so callers can clean up even if a later step fails.
 */
export async function editorFile(page: Page, sel: (k: string) => string, content = '', onCreated?: (name: string) => void) {
  const name = await uploadFile(page, content);
  onCreated?.(name);
  await openInEditor(page, sel, name);
  // Editors render one element per line: compare without the line breaks.
  await expect(editorText(page, sel)).toHaveText(content.replace(/\n/g, ''));
  return name;
}

/** On narrow layouts the workspace pane overlays other panes: hide it while `target` is covered (openWorkspace shows it again). */
export async function uncover(page: Page, target: Locator) {
  const covered = await target.evaluate(el => {
    const r = el.getBoundingClientRect();
    const hit = document.elementFromPoint(r.left + Math.min(20, r.width / 2), r.top + Math.min(10, r.height / 2));
    return !!hit && !el.contains(hit) && !!hit.closest('aside, [role=complementary]');
  }).catch(() => false);
  const drawerVisible = await page.locator('.workbench-sidebar.drawer').isVisible().catch(() => false);
  if (!covered && !drawerVisible) return;
  // Piclaw v4 owns Explorer in the native activity bar. Compact layouts
  // expose the same view toggle through the workbench menu instead.
  if (await explorerTab(page).isVisible()) await explorerTab(page).click();
  else await toggleExplorerView(page);
  await expect(pane(page)).toBeHidden();
}

/** Make the active editor reachable (see uncover). */
export const uncoverEditor = (page: Page, sel: (k: string) => string) => uncover(page, editorText(page, sel));

/** Type at the end of the active editor and check the text arrived (a click can land before the editor takes focus). */
export async function typeInEditor(page: Page, sel: (k: string) => string, text: string) {
  for (let attempt = 1; ; attempt++) {
    const before = (await editorText(page, sel).textContent()) ?? '';
    await editorText(page, sel).click();
    // Keys typed without editor focus would reach the page (e.g. open a typeahead menu).
    await expect(editorText(page, sel)).toBeFocused();
    await page.keyboard.press('ControlOrMeta+End');
    await page.keyboard.type(text);
    const arrived = await expect(editorText(page, sel)).toHaveText(before + text, { timeout: 3_000 }).then(() => true, () => false);
    if (arrived) return;
    if (attempt === 2 || ((await editorText(page, sel).textContent()) ?? '') !== before) {
      await expect(editorText(page, sel)).toHaveText(before + text);
      return;
    }
  }
}

/** The active editor's Save control (other panes, e.g. a plan editor, may show a disabled Save). */
export const saveButton = (page: Page) => page.getByRole('button', { name: /^save$/i }).filter({ visible: true }).and(page.locator(':enabled')).first();

/**
 * Save the active tab and wait until it no longer reports unsaved changes. `retry` (setup only) presses Save once more
 * if the first press did not take.
 */
export async function save(page: Page, name: string, { retry = false } = {}) {
  await saveButton(page).click();
  if (retry && !(await expect(closeControl(page, name)).toHaveAccessibleName(/^close\b/i, { timeout: 5_000 }).then(() => true, () => false))) {
    await saveButton(page).click();
  }
  await expect(closeControl(page, name)).toHaveAccessibleName(/^close\b/i);
}

/** Close any open tabs for `names` (discarding changes) and delete the files. Never throws; logs what it could not do. */
export async function removeFiles(page: Page, names: string[]) {
  const t = { timeout: 5_000 };
  const accept = (d: any) => void d.accept().catch(() => {});
  page.on('dialog', accept);
  try {
    for (const name of names) {
      if (await tab(page, name).count().catch(() => 0)) await closeControl(page, name).click(t).catch(e => console.log(`removeFiles: close ${name}: ${e.message.split('\n')[0]}`));
    }
    await openWorkspace(page).catch(() => {});
    for (const name of names) {
      await pane(page).getByRole('button', { name: /^refresh tree$/i }).click(t).catch(() => {});
      await page.waitForTimeout(500);
      let row = await treeRow(page, name).catch(() => null);
      if (!row) {
        // A refresh can leave a root file unlisted (rcarmo/piclaw#1520); a reload lists it.
        await page.reload().catch(() => {});
        await openWorkspace(page).catch(() => {});
        row = await treeRow(page, name).catch(() => null);
      }
      if (!row) { console.log(`removeFiles: no row ${name}`); continue; }
      await row.click(t).catch(() => {});
      const selected = await expect.poll(() => previewPath(page), t).toBe(name).then(() => true, () => false);
      if (!selected) { console.log(`removeFiles: ${name} not previewed (preview ${await previewPath(page)})`); continue; }
      await pane(page).getByRole('button', { name: /^delete file$/i }).click(t).catch(e => console.log(`removeFiles: delete ${name}: ${e.message.split('\n')[0]}`));
      await expect.poll(async () => (await treeRow(page, name)) === null, t).toBe(true).catch(() => console.log(`removeFiles: ${name} still listed`));
    }
  } finally {
    page.off('dialog', accept);
  }
}

/**
 * Delete every "untitled" file New file creates (the suite runs one worker; only specs create these names), so each
 * test starts clean even if an earlier cleanup could not confirm a deletion. Never throws.
 */
export async function purgeUntitled(page: Page) {
  const t = { timeout: 5_000 };
  const accept = (d: any) => void d.accept().catch(() => {});
  page.on('dialog', accept);
  try {
    await openWorkspace(page).catch(() => {});
    for (let i = 0, reloaded = false; i < 40; i++) {
      await pane(page).getByRole('button', { name: /^refresh tree$/i }).click(t).catch(() => {});
      await page.waitForTimeout(400);
      const text = await pane(page).innerText().catch(() => '');
      const names = [...new Set([...(text.match(/\buntitled(?:-\d+)?\.md\b/g) ?? []), ...(text.match(FIXTURE_FILE) ?? [])])];
      let row = null;
      for (const name of names) if ((row = await treeRow(page, name).catch(() => null))) break;
      if (!row) {
        if (reloaded || !names.length) break;
        // A refresh can leave root entries stale (rcarmo/piclaw#1520); a reload lists them.
        reloaded = true;
        await page.reload().catch(() => {});
        await openWorkspace(page).catch(() => {});
        continue;
      }
      await row.click(t).catch(() => {});
      await page.waitForTimeout(300);
      await pane(page).getByRole('button', { name: /^delete file$/i }).click(t).catch(() => {});
      await page.waitForTimeout(400);
    }
  } finally {
    page.off('dialog', accept);
  }
}

/**
 * A point of `target` that is actually exposed, with the pointer moved there. On narrow layouts floating shell controls
 * can cover part of a tab or toolbar button; a user presses the uncovered part.
 */
export async function exposedPoint(page: Page, target: Locator) {
  await expect(target).toBeVisible();
  const box = (await target.boundingBox())!;
  // Hover each candidate first: hover can reveal controls (a tab's close button) that then take the press.
  for (const fy of [0.5, 0.3, 0.7]) for (const fx of [0.5, 0.35, 0.2, 0.1, 0.65, 0.8, 0.9]) {
    const x = box.x + box.width * fx, y = box.y + box.height * fy;
    await page.mouse.move(x, y);
    const exposed = await target.evaluate((el, [px, py]) => {
      const hit = document.elementFromPoint(px, py);
      // Never a nested control unless that control is the target.
      const control = hit?.closest('button, [role=button], a');
      return !!hit && el.contains(hit) && (!control || control === el || !el.contains(control));
    }, [x, y]);
    if (exposed) return { x, y };
  }
  throw new Error('exposedPoint: target is fully covered');
}

/** Click (or right-click) an exposed point of `target` (see exposedPoint). */
export async function clickVisible(page: Page, target: Locator, button: 'left' | 'right' = 'left') {
  const { x, y } = await exposedPoint(page, target);
  await page.mouse.click(x, y, { button });
}

/** Open an existing file in an editor tab (reusing an open tab) and make the editor reachable. */
export async function openInEditor(page: Page, sel: (k: string) => string, name: string) {
  if (!(await tab(page, name).count())) {
    await openWorkspace(page);
    // A root entry can stay unlisted until the tree is refreshed (rcarmo/piclaw#1520). Never reload here: a reload
    // discards the other open editor tabs.
    await expect.poll(async () => {
      if (await treeRow(page, name)) return true;
      await pane(page).getByRole('button', { name: /^refresh tree$/i }).click();
      return false;
    }, { message: `tree row ${name}` }).toBe(true);
    // A click that lands while a refresh re-renders the tree is lost: click the row again.
    await expect(async () => {
      await (await treeRow(page, name))!.click();
      await expect.poll(() => previewPath(page), { timeout: 3_000 }).toBe(name);
    }).toPass({ timeout: 15_000 });
    if (!(await tab(page, name).count())) await pane(page).getByRole('button', { name: /^open in editor$/i }).click();
  }
  await uncoverEditor(page, sel);
  await uncover(page, tab(page, name));
  await clickVisible(page, tab(page, name));
  await expect(tab(page, name)).toHaveAttribute('aria-selected', 'true');
}

/** A workspace tree row, refreshing (and finally reloading) while a root entry is stale (rcarmo/piclaw#1520). */
export async function rowOf(page: Page, name: string) {
  await openWorkspace(page);
  for (let i = 0; i < 6; i++) {
    const row = await treeRow(page, name);
    if (row) return row;
    if (i === 3) { await page.reload(); await openWorkspace(page); }
    else await pane(page).getByRole('button', { name: /^refresh tree$/i }).click();
    await page.waitForTimeout(700);
  }
  throw new Error(`no tree row ${name}`);
}
