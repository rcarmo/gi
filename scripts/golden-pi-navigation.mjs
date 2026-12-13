// Extract navigation defaults from the published pi-tui package, not Gi code.
// bun scripts/golden-pi-navigation.mjs /absolute/path/to/pi-tui-1.5.0
import { resolve, join } from 'node:path';
import { goldenPath, piTUIReferenceVersion, requirePiReference } from './pi-reference.mjs';
const root = resolve(process.argv[2] || '');
requirePiReference(resolve(root, '..', '..'), ['@earendil-works/pi-tui']);
const { TUI_KEYBINDINGS } = await import(join(root, 'dist/keybindings.js'));
const ids = ['tui.editor.cursorLineStart', 'tui.editor.cursorLineEnd', 'tui.altScreen.top', 'tui.altScreen.bottom'];
const bindings = Object.fromEntries(ids.map(id => [id, [TUI_KEYBINDINGS[id].defaultKeys].flat()]));
await Bun.write(goldenPath(`pi-${piTUIReferenceVersion}-navigation.json`), JSON.stringify(bindings, null, 2) + '\n');
