/**
 * settings-tab-bridge.ts — routes Settings requests to a work-area tab.
 *
 * In the Classic workbench, every request to open Settings (activity bar,
 * menu, keyboard shortcut, compose commands, server events) opens or focuses
 * the Settings tab. A requested section is left for the tab's content to
 * pick up, and an already-open tab switches section from the same event.
 */
import { useEffect } from '../vendor/preact-htm.js';
import { consumeRequestedSettingsOpenState, normalizeSettingsSectionId } from './settings-dialog-events.js';
import { SETTINGS_TAB_PATH } from '../panes/settings-pane.js';
import { tabStore } from '../panes/tab-store.js';
import { matchesKeyboardShortcutAction } from '../ui/keyboard-shortcuts.js';
import { EDITOR_MIN_WIDTH_EVENT } from '../ui/use-splitters.js';

/** Settings sections need roughly this much room before their two-column layout. */
const SETTINGS_TAB_MIN_WIDTH = 720;

export const SETTINGS_TAB_OPENING_EVENT = 'gi:settings-tab-opening';

export function settingsTabSection(): string | null {
  return normalizeSettingsSectionId((tabStore.getViewState(SETTINGS_TAB_PATH) as { settingsSection?: string } | undefined)?.settingsSection);
}

export function rememberSettingsSection(section: string) {
  const next = { ...tabStore.getViewState(SETTINGS_TAB_PATH), settingsSection: section };
  tabStore.saveViewState(SETTINGS_TAB_PATH, next);
}

export function SettingsTabBridge({ openEditor }: { openEditor: (path: string, options?: { label?: string }) => void }) {
  useEffect(() => {
    const open = (section: string | null) => {
      consumeRequestedSettingsOpenState();
      const next = section ?? settingsTabSection();
      window.dispatchEvent(new CustomEvent(SETTINGS_TAB_OPENING_EVENT, { detail: { section: next } }));
      openEditor(SETTINGS_TAB_PATH, { label: 'Settings' });
      if (section) rememberSettingsSection(section);
      // After the editor area has rendered, widen it if there is room.
      requestAnimationFrame(() => window.dispatchEvent(new CustomEvent(EDITOR_MIN_WIDTH_EVENT, { detail: { width: SETTINGS_TAB_MIN_WIDTH } })));
    };
    const onOpenSettings = (event: Event) => open(normalizeSettingsSectionId((event as CustomEvent)?.detail?.section));
    const onKeyDown = (event: KeyboardEvent) => {
      if (!event.isComposing && !event.defaultPrevented && matchesKeyboardShortcutAction(event, 'openSettings')) {
        event.preventDefault();
        event.stopPropagation();
        open(null);
      }
    };
    window.addEventListener('piclaw:open-settings', onOpenSettings);
    window.addEventListener('keydown', onKeyDown, true);
    const pending = consumeRequestedSettingsOpenState();
    if (pending.open) open(pending.section);
    return () => {
      window.removeEventListener('piclaw:open-settings', onOpenSettings);
      window.removeEventListener('keydown', onKeyDown, true);
    };
  }, [openEditor]);
  return null;
}
