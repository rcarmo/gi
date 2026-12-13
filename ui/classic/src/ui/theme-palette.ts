import {
  paletteVariables as piclawPaletteVariables,
  readableThemeColor,
} from '../../piclaw/web-4.0.8/web/src/ui/theme-palette.js';

export { readableThemeColor, themeAlpha, themeContrast, themeForeground } from '../../piclaw/web-4.0.8/web/src/ui/theme-palette.js';

export function paletteVariables(...args: Parameters<typeof piclawPaletteVariables>) {
  const vars = piclawPaletteVariables(...args);
  const surfaces = ['--bg-primary', '--bg-secondary', '--bg-hover'].map(name => vars[name]);
  const foreground = vars['--text-primary'];
  const readable = (name: string, minimum: number) => readableThemeColor(vars[name], foreground, surfaces, minimum);

  // Charts need 3:1 against their surfaces and track. The same hues need
  // 4.5:1 when used as small allowance text, so keep separate tokens.
  for (let n = 1; n <= 6; n++) vars[`--workbench-chart-${n}`] = readable(`--chart-${n}`, 3);
  vars['--workbench-ahead-text'] = readable('--warning-color', 4.5);
  vars['--workbench-behind-text'] = readable('--success-color', 4.5);
  return vars;
}
