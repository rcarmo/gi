// Golden data for gi's port of Pi's /settings (internal/tui/settings_menu.go):
// pi-tui's SettingsList inside Pi's selector borders, with Pi's items for
// the settings gi implements, rendered as plain text after each key.
//   bun scripts/golden-settings.mjs [node_modules dir]
import { writeFileSync } from "node:fs";
import { goldenPath, requirePiReference } from "./pi-reference.mjs";

const root = process.argv[2];
if (!root) throw new Error("Pass the pinned Pi node_modules directory");
requirePiReference(root, ["@earendil-works/pi-tui", "@earendil-works/pi-coding-agent"]);
const agent = `${root}/@earendil-works/pi-coding-agent/dist`;
const { SettingsSelectorComponent } = await import(`${agent}/modes/interactive/components/settings-selector.js`);
const { SETTINGS_DEFAULTS } = await import(`${agent}/core/settings-defaults.js`);
const { initTheme, getSettingsListTheme } = await import(`${agent}/modes/interactive/theme/theme.js`);
const { DynamicBorder } = await import(`${agent}/modes/interactive/components/dynamic-border.js`);
const { KeybindingsManager } = await import(`${agent}/core/keybindings.js`);
const tui = await import(`${root}/@earendil-works/pi-tui/dist/index.js`);
initTheme("dark");
tui.setKeybindings(new KeybindingsManager());
const availableThemes = ["system", "dark", "light", "ocean"];

const strip = (s) => s.replace(/\x1b\[[0-9;]*m/g, "").replace(/\x1b_[^\x07]*\x07/g, "");
// Read the items, order, descriptions and submenus from the published selector,
// then omit the settings Gi has not implemented from this comparison.
const implemented = new Set([
	"autocompact", "editor-padding", "output-padding", "autocomplete-max-visible", "terminal-progress", "steering-mode", "follow-up-mode", "default-project-trust", "double-escape-action", "fullscreen-exit-output", "fullscreen-scrollbar", "fullscreen-copy-on-select",
	"hide-thinking", "quiet-startup", "tree-filter-mode", "tui-mode",
	"fullscreen-wheel-scroll-lines", "theme",
]);
let previews = [];
const items = (theme = "system") => {
	const selector = new SettingsSelectorComponent({
		...SETTINGS_DEFAULTS,
		autoCompact: true,
		availableDefaultModels: [],
		currentTheme: theme,
		terminalTheme: "dark",
		availableThemes,
	}, { onThemePreview: (name) => previews.push(name) });
	return selector.settingsList.items.filter((item) => implemented.has(item.id));
};
const keys = { up: "\x1b[A", down: "\x1b[B", enter: "\r", space: " ", backspace: "\x7f", esc: "\x1b" };
const scenarios = {
	"editor-padding": [["type", "editor padding"], "enter", "enter"],
	"output-padding": [["type", "output padding"], "enter", "enter"],
	"autocomplete-max-visible": [["type", "autocomplete"], "enter", "enter"],
	cycle: ["enter", "down", "down", "down", "down", "space", "down", "enter", "enter", "up", "up", "up", "up", "up", "up", "enter", "down", "down", "down", "down", "down", "down", "down", "enter"],
	search: [["type", "wheel"], "space", "enter", "backspace", "backspace", "backspace", "backspace", "backspace", ["type", "zzz"], "backspace", "backspace", "backspace", "down"],
	// The theme submenu: previews while moving, Enter saves, Escape restores.
	"theme-single": ["up", "enter", "down", "down", "down", "up", "enter"],
	"theme-cancel": ["up", "enter", "down", "down", "esc", "esc"],
	"theme-automatic": ["up", "enter", "down", "enter", "enter", "down", "down", "enter", "down", "enter", "up", "esc", "down", "down", "space"],
	"theme-pair": ["up", "enter", "down", "down", "down", "enter", "up", "enter", "esc"],
};
const initialTheme = { "theme-pair": "light/ocean" };
const out = {};
for (const width of [80, 50]) {
	for (const [name, steps] of Object.entries(scenarios)) {
		const changes = [];
		previews = [];
		const list = new tui.SettingsList(items(initialTheme[name]), 10, getSettingsListTheme(), (id, value) => changes.push([id, value]), () => {}, { enableSearch: true });
		const render = () => [new DynamicBorder(), list, new DynamicBorder()].flatMap((c) => c.render(width)).map((l) => strip(l).trimEnd());
		const states = [{ step: "open", rows: render(), changes: [], previews: [] }];
		for (const step of steps) {
			const before = changes.length;
			const previewsBefore = previews.length;
			if (Array.isArray(step)) for (const ch of step[1]) list.handleInput(ch);
			else list.handleInput(keys[step]);
			states.push({ step: Array.isArray(step) ? step.join(":") : step, rows: render(), changes: changes.slice(before), previews: previews.slice(previewsBefore) });
		}
		(out[name] ??= { steps, widths: {} }).widths[width] = states;
	}
}
writeFileSync(goldenPath("pi-settings.json"), JSON.stringify(out, null, 1) + "\n");
