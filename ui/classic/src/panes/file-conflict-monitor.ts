/**
 * file-conflict-monitor.ts — Reusable revision-safe external-change detector.
 *
 * Native workspace-update events are handled immediately. Polling remains a
 * fallback for runtimes that cannot publish a change (or for a missed event).
 */

import {
  approveWorkspaceOverwrite,
  clearWorkspaceOverwriteApproval,
  getWorkspaceFileSnapshot,
  getWorkspaceFileStat,
} from '../api.js';
import { reviewOverwrite, snapshotRevision } from '../gi-revision-state.js';

export interface FileConflictMonitorOptions {
  path: string;
  getCurrentMtime: () => string | null;
  anchorParent: HTMLElement;
  anchorBefore: HTMLElement;
  onReload: () => void | Promise<void>;
  /** Return true when a clean editor handled the change without a conflict bar. */
  onExternalChange?: () => boolean | Promise<boolean>;
  onSaveCopy: (copyPath: string) => void | Promise<void>;
  onOverwrite: () => void | Promise<void>;
  pollMs?: number;
  ownerDocument?: Document;
}

export interface FileConflictMonitor {
  start(): void;
  stop(): void;
  checkNow(): Promise<void>;
  onSaved(newMtime: string | null): void;
  dispose(): void;
}

function generateCopyPath(originalPath: string): string {
  const dot = originalPath.lastIndexOf('.');
  const hasExtension = dot > originalPath.lastIndexOf('/');
  const ext = hasExtension ? originalPath.slice(dot) : '';
  const base = hasExtension ? originalPath.slice(0, dot) : originalPath;
  const stamp = new Date().toISOString().replace(/[:.]/g, '-').slice(0, 19);
  return `${base}.${stamp}${ext}`;
}

function changedPathsFor(event: Event): string[] | null {
  const detail = (event as CustomEvent).detail;
  const updates = detail && Array.isArray(detail.updates) ? detail.updates : (Array.isArray(detail) ? detail : null);
  if (!updates) return null;
  const result: string[] = [];
  for (const update of updates) {
    const paths = Array.isArray(update?.changed_paths) ? update.changed_paths : [];
    for (const path of paths) {
      if (typeof path === 'string' && path.trim()) result.push(path.trim());
    }
    const path = typeof update?.path === 'string' ? update.path.trim() : '';
    if (!paths.length && path) result.push(path);
  }
  return result.length ? result : ['.'];
}

export function createFileConflictMonitor(opts: FileConflictMonitorOptions): FileConflictMonitor {
  const {
    path,
    getCurrentMtime,
    anchorParent,
    anchorBefore,
    onReload,
    onExternalChange,
    onSaveCopy,
    onOverwrite,
    pollMs = 3000,
    ownerDocument = document,
  } = opts;

  let timer: ReturnType<typeof setInterval> | null = null;
  let barEl: HTMLElement | null = null;
  let detected = false;
  let disposed = false;
  let checking = false;
  let checkAgain = false;
  let actionBusy = false;
  let listening = false;

  const isRelevant = (event: Event) => {
    const paths = changedPathsFor(event);
    return paths === null || paths.some(changed => changed === '.' || changed === path);
  };

  async function checkMtime(force = false) {
    if (disposed || detected) return;
    if (checking) {
      if (force) checkAgain = true;
      return;
    }
    const knownMtime = getCurrentMtime();
    if (!knownMtime) return;
    checking = true;
    try {
      if (!force) {
        const stat = await getWorkspaceFileStat(path);
        if (disposed || !stat?.mtime || getCurrentMtime() !== knownMtime || stat.mtime === knownMtime) return;
      }
      if (await onExternalChange?.()) return;
      if (disposed || getCurrentMtime() !== knownMtime) return;
      detected = true;
      stopPolling();
      showBar();
    } catch (err) {
      // Network errors are expected during reloads/reconnects; the next poll retries.
      if (typeof console !== 'undefined') console.debug('[file-conflict-monitor] change check skipped:', err);
    } finally {
      checking = false;
      if (!disposed && checkAgain) {
        checkAgain = false;
        void checkMtime(true);
      }
    }
  }

  function startPolling() {
    stopPolling();
    if (disposed) return;
    timer = setInterval(() => void checkMtime(), pollMs);
  }

  function stopPolling() {
    if (timer) { clearInterval(timer); timer = null; }
  }

  async function reload() {
    dismissBar();
    await onReload();
  }

  async function overwrite() {
    if (actionBusy || disposed) return;
    actionBusy = true;
    try {
      // Review the exact remote bytes and revision now, not an error response or a stale poll.
      const snapshot = await getWorkspaceFileSnapshot(path, 256 * 1024, 'edit');
      const revision = snapshotRevision(snapshot);
      if (revision === null || !(await reviewOverwrite(ownerDocument, path, snapshot))) return;
      approveWorkspaceOverwrite(path, revision);
      try {
        await onOverwrite();
      } finally {
        // A failed/cancelled save or an editor that became read-only must not leave approval behind.
        clearWorkspaceOverwriteApproval(path);
      }
    } finally {
      actionBusy = false;
    }
  }

  function showBar() {
    if (barEl || disposed) return;
    const bar = ownerDocument.createElement('div');
    bar.className = 'editor-conflict-bar';
    bar.innerHTML = `
      <span class="editor-conflict-text">File changed on disk</span>
      <div class="editor-conflict-actions">
        <button class="editor-conflict-btn" data-action="reload" title="Discard and reload from disk">Reload</button>
        <button class="editor-conflict-btn" data-action="save-copy" title="Save current content with a new name">Save copy</button>
        <button class="editor-conflict-btn" data-action="overwrite" title="Overwrite the disk version">Overwrite</button>
        <button class="editor-conflict-btn editor-conflict-dismiss" data-action="dismiss" title="Dismiss">\u00d7</button>
      </div>
    `;
    bar.addEventListener('click', async (event) => {
      const button = (event.target as HTMLElement).closest('[data-action]');
      if (!button || actionBusy) return;
      const action = button.getAttribute('data-action');
      try {
        if (action === 'reload') await reload();
        else if (action === 'save-copy') await onSaveCopy(generateCopyPath(path));
        else if (action === 'overwrite') await overwrite();
        else if (action === 'dismiss') dismissBar();
      } catch (err) {
        if (typeof console !== 'undefined') console.error('[file-conflict-monitor] action failed:', err);
      }
    });
    barEl = bar;
    anchorParent.insertBefore(bar, anchorBefore);
  }

  function dismissBar() {
    if (barEl) { barEl.remove(); barEl = null; }
    detected = false;
    startPolling();
  }

  const onWorkspaceUpdate = (event: Event) => {
    if (isRelevant(event)) void checkMtime(true);
  };

  return {
    checkNow: async () => { await checkMtime(true); },
    start() {
      startPolling();
      if (!listening) {
        ownerDocument.defaultView?.addEventListener('workspace-update', onWorkspaceUpdate);
        listening = true;
      }
    },
    stop() { stopPolling(); },
    onSaved(_newMtime: string | null) {
      detected = false;
      actionBusy = false;
      if (barEl) { barEl.remove(); barEl = null; }
      startPolling();
    },
    dispose() {
      disposed = true;
      stopPolling();
      clearWorkspaceOverwriteApproval(path);
      if (listening) {
        ownerDocument.defaultView?.removeEventListener('workspace-update', onWorkspaceUpdate);
        listening = false;
      }
      if (barEl) { barEl.remove(); barEl = null; }
    },
  };
}
