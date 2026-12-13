// Narrow compatibility override for the pinned Post component. Keep every
// other supplied helper, but absence of writeText is not clipboard success.
export * from './components/post-runtime-safety.js';
import { writeClipboardDataViaExecCommand } from './components/post-runtime-safety.js';

export async function writeClipboardTextBestEffort(
    clipboard: { writeText?: (value: string) => Promise<unknown> } | null | undefined,
    value: string,
): Promise<boolean> {
    try {
        if (typeof clipboard?.writeText !== 'function') return false;
        await clipboard.writeText(value);
        return true;
    } catch { return false; }
}

export async function copyTextToClipboard(text: string): Promise<boolean> {
    if (!text) return false;
    if (writeClipboardDataViaExecCommand(document as unknown as Parameters<typeof writeClipboardDataViaExecCommand>[0], { text })) return true;
    if (await writeClipboardTextBestEffort(navigator.clipboard, text)) return true;
    const input = document.createElement('textarea');
    const focused = document.activeElement as HTMLElement | null;
    input.value = text;
    input.readOnly = true;
    Object.assign(input.style, { position: 'fixed', opacity: '0', pointerEvents: 'none' });
    document.body.appendChild(input);
    try {
        input.select();
        return document.execCommand('copy');
    } catch { return false; }
    finally {
        input.remove();
        focused?.focus({ preventScroll: true });
    }
}
