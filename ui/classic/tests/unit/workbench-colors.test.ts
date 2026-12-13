import { describe, expect, test } from 'bun:test';
import { paletteVariables, themeContrast } from '../../src/ui/theme-palette.js';
import { WEB_THEME_PRESETS } from '../../piclaw/web-4.0.8/src/core/ui-theme-catalogue.js';

describe('workbench theme contrast', () => {
  for (const preset of WEB_THEME_PRESETS) {
    for (const mode of ['light', 'dark'] as const) {
      const palette = preset[mode];
      if (!palette) continue;
      test(`${preset.id} ${mode}`, () => {
        const vars = paletteVariables(palette, mode);
        for (const surface of ['--bg-primary', '--bg-secondary', '--bg-hover']) {
          for (let n = 1; n <= 6; n++) {
            expect(themeContrast(vars[`--workbench-chart-${n}`], vars[surface])).toBeGreaterThanOrEqual(3);
          }
          expect(themeContrast(vars['--workbench-ahead-text'], vars[surface])).toBeGreaterThanOrEqual(4.5);
          expect(themeContrast(vars['--workbench-behind-text'], vars[surface])).toBeGreaterThanOrEqual(4.5);
        }
      });
    }
  }
  test('keeps already readable colors unchanged', () => {
    const preset = WEB_THEME_PRESETS.find(p => p.id === 'default')!.light!;
    const vars = paletteVariables({ ...preset, accent: '#145cc0', warning: '#754100', success: '#006433' }, 'light');
    expect(vars['--workbench-chart-1']).toBe('#145cc0');
    expect(vars['--workbench-ahead-text']).toBe('#754100');
    expect(vars['--workbench-behind-text']).toBe('#006433');
  });
});
