/**
 * Plan sidebar (shared @ux-shared-009..012 and Classic @ux-original-009..012 describe the same contracts).
 * The model drives the session-scoped "plan" tool through fixture tool directives; the UI is read via its editor textbox.
 */
import { test, expect } from '../fixtures';
import type { Page } from '@playwright/test';
import type { Runtime } from '../runtime';
import { randomUUID } from 'node:crypto';

const esc = (s: string) => s.replace(/[[\]]/g, m => '\\' + m);

async function send(page: Page, sel: (k: string) => string, text: string, reply: string) {
  const input = page.locator(sel('composeInput'));
  // Start each turn from an idle composer, and confirm the submission was accepted.
  await expect(page.locator(sel('stopButton'))).toHaveCount(0, { timeout: 20_000 });
  await input.fill(text);
  // Exercise the composer keyboard path once; never resend an uncertain turn.
  await input.press('Enter');
  await expect(input).toHaveValue('');
  await expect(page.locator(sel('agentPost')).filter({ hasText: reply })).toHaveCount(1, { timeout: 20_000 });
}

/** Run one plan tool call; returns the tool result text the model received. */
async function planTool(page: Page, runtime: Runtime, sel: (k: string) => string, args: object, n: string) {
  const activation = runtime.activationTurn(['plan']);
  if (activation) await send(page, sel, `${activation.replace('[after-tool:activated]', `[after-tool:activated-${n}]`)} activate ${n}`, `activated-${n}`);
  const tag = `plan-${randomUUID().slice(0, 6)}`;
  await send(page, sel, `[tool:plan ${esc(JSON.stringify(args))}][after-tool:${tag}] plan ${n}`, tag);
  const log = await runtime.modelLog();
  return String(log.filter(e => e.toolFollowUp).at(-1)?.toolResult ?? '');
}

async function showPlan(page: Page) {
  const pane = page.locator('.editor-pane-container .plan-pane');
  if (!(await pane.isVisible())) {
    await page.getByRole('button', { name: 'Menu', exact: true }).click();
    await page.getByRole('menuitem', { name: 'Plan', exact: true }).click();
  }
  const editor = pane.locator('textarea[aria-label="Plan Markdown"]');
  if (!(await editor.isVisible())) await pane.getByRole('button', { name: 'Edit', exact: true }).click();
  await expect(editor).toBeVisible();
  return editor;
}

const editorText = async (editor: ReturnType<Page['locator']>) => (await editor.inputValue()).trim();

async function replaceEditor(_page: Page, editor: ReturnType<Page['locator']>, text: string) {
  await editor.fill(text);
}

for (const id of ['@ux-shared-009', '@ux-original-009']) {
  test(`${id} Edit and save Plan Markdown`, async ({ page, runtime, sel }) => {
    const n = randomUUID().slice(0, 8);
    await page.goto((await runtime.newSession()).url);
    const editor = await showPlan(page);
    await replaceEditor(page, editor, `- [ ] saved ${n}`);
    await page.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(page.locator('.plan-pane').getByRole('button', { name: 'Edit', exact: true })).toBeEnabled();
    expect(await planTool(page, runtime, sel, { action: 'read' }, n)).toContain(`saved ${n}`);
    await page.reload();
    await expect.poll(async () => editorText(await showPlan(page))).toContain(`saved ${n}`);
  });
}

for (const id of ['@ux-shared-010', '@ux-original-010']) {
  test(`${id} Preserve dirty Plan text on a remote update`, async ({ page, runtime, sel }) => {
    const n = randomUUID().slice(0, 8);
    await page.goto((await runtime.newSession()).url);
    const editor = await showPlan(page);
    await replaceEditor(page, editor, `- [ ] local ${n}`);
    await planTool(page, runtime, sel, { action: 'write', markdown: `- [ ] remote ${n}` }, n);
    await page.waitForTimeout(1500);
    expect(await editorText(editor)).toContain(`local ${n}`);
    const plan = page.locator('.plan-pane');
    await expect(plan.getByRole('button', { name: 'Refresh', exact: true })).toBeDisabled();
    await plan.getByRole('button', { name: 'Cancel', exact: true }).click();
    await plan.getByRole('button', { name: 'Refresh', exact: true }).click();
    await expect(plan.getByText(`remote ${n}`, { exact: true })).toBeVisible();
  });
}

for (const id of ['@ux-shared-011', '@ux-original-011']) {
  test(`${id} Submit Plan to the captured session`, async ({ page, runtime, sel }) => {
    const n = randomUUID().slice(0, 8);
    await page.goto((await runtime.newSession()).url);
    const editor = await showPlan(page);
    await replaceEditor(page, editor, `- [ ] submit ${n}`);
    const input = page.locator(sel('composeInput'));
    await input.fill(`draft ${n}`, { force: true });
    await page.getByRole('button', { name: /submit to model/i }).click();
    // The saved Plan becomes a message in this session; the composer draft is untouched.
    await expect(page.locator(sel('timelinePost')).filter({ hasText: `submit ${n}` }).first()).toBeVisible({ timeout: 20_000 });
    await expect(input).toHaveValue(`draft ${n}`);
    await page.reload();
    await expect.poll(async () => editorText(await showPlan(page))).toContain(`submit ${n}`);
  });
}

for (const id of ['@ux-shared-012', '@ux-original-012']) {
  test(`${id} Plan Markdown, progress and the session-scoped plan tool`, async ({ page, runtime, sel }) => {
    const n = randomUUID().slice(0, 8);
    const markdown = `## Heading ${n}\n- [ ] pending ${n}\n- [-] doing ${n}\n- [x] done ${n}`;
    await page.goto((await runtime.newSession()).url);
    expect(await planTool(page, runtime, sel, { action: 'write', markdown }, n)).not.toMatch(/error|not found/i);
    await page.reload();
    const editor = await showPlan(page);
    const text = await editorText(editor);
    for (const line of markdown.split('\n')) expect(text).toContain(line);
    // Progress derives from checklist items only (the heading is not an item).
    await expect(page.getByRole('meter', { name: 'Plan progress' })).toHaveAttribute('aria-valuenow', '33');
    expect(await planTool(page, runtime, sel, { action: 'read' }, n)).toContain(`- [-] doing ${n}`);
    // Another session's Plan is unchanged.
    await page.goto((await runtime.newSession()).url);
    expect(await editorText(await showPlan(page))).not.toContain(n);
  });
}
