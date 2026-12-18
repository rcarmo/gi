/**
 * Classic's build view of Piclaw: the web sources vendored unmodified under piclaw/web-<version>/ (written by
 * scripts/vendor-piclaw.mjs, pinned by SHA256SUMS) with Classic's src/ as an overlay. A module at `web/src/<path>`
 * is Classic's `src/<path>` when that file exists (Gi's own modules and adapters), otherwise Piclaw's; extension
 * sources (`extensions/…`) are always Piclaw's. The adapter only resolves Gi overlays and asset URLs; component behaviour is owned in Gi source overlays.
 */
import { createHash } from 'node:crypto';
import { existsSync, readdirSync, readFileSync } from 'node:fs';
import { dirname, join, relative, resolve, sep } from 'node:path';

const CODEMIRROR = '/editor-vendor/codemirror.js';

/** The single vendored tree, e.g. piclaw/web-3.3.4 (relative to ui/classic). */
export function piclawWebDir(root) {
  const dirs = readdirSync(resolve(root, 'piclaw')).filter(d => d.startsWith('web-'));
  if (dirs.length !== 1) throw new Error(`expected exactly one piclaw/web-* directory, found ${dirs.join(', ') || 'none'}`);
  return `piclaw/${dirs[0]}`;
}

/** Fail unless every vendored file matches SHA256SUMS. */
export function verifyPiclawWeb(root) {
  const dir = resolve(root, piclawWebDir(root));
  for (const line of readFileSync(resolve(dir, 'SHA256SUMS'), 'utf8').trim().split('\n')) {
    const [sum, file] = line.split(/\s+/);
    const actual = createHash('sha256').update(readFileSync(resolve(dir, file))).digest('hex');
    if (actual !== sum) throw new Error(`vendored Piclaw source changed: ${file} (${actual})`);
  }
  return dir;
}

/** Replace each anchor (all occurrences); fail the build if an anchor moved. */
export function patch(source, file, pairs) {
  for (const [from, to] of pairs) {
    if (!source.includes(from)) throw new Error(`Piclaw anchor changed in ${file}: ${from}`);
    source = source.replaceAll(from, to);
  }
  return source;
}

/** Resolve a logical runtime/ path (web/src/…, extensions/…) to a file: Classic overlay first, then vendored. */
export function overlayResolver(root) {
  const vendored = resolve(root, piclawWebDir(root));
  const src = resolve(root, 'src');
  const candidates = (p) => [p, p.replace(/\.js$/, '.ts'), `${p}.ts`, join(p, 'index.ts')];
  const logicalOf = (file) => file.startsWith(src + sep) ? join('web/src', relative(src, file))
    : file.startsWith(vendored + sep) ? relative(vendored, file) : null;
  return {
    vendored, src, logicalOf,
    resolve(importer, spec) {
      // Imports from elsewhere (unit tests) that name a path under src/ get the same overlay view.
      const from = logicalOf(importer);
      const outside = from ? null : logicalOf(resolve(dirname(importer), spec));
      if (!from && !outside) return null;
      const logical = outside || join(dirname(from), spec);
      if (logical.startsWith('..')) return null;
      for (const c of candidates(logical)) {
        const o = c.startsWith('web/src/') ? join(src, c.slice('web/src/'.length)) : null;
        if (o && existsSync(o) && !o.endsWith(sep)) return o;
      }
      for (const c of candidates(logical)) if (existsSync(join(vendored, c))) return join(vendored, c);
      return null;
    },
  };
}

export function piclawWebAdapter(root) {
  verifyPiclawWeb(root);
  const overlay = overlayResolver(root);
  return { name: 'piclaw-web', setup(build) {
    build.onResolve({ filter: /^#editor-vendor\/codemirror$/ }, () => ({ path: CODEMIRROR, external: true }));
    build.onLoad({ filter: /[\/]web-[^\/]+[\/]web[\/]src[\/]ui[\/]app-shell-state\.ts$/ }, async args => ({
      contents: (await Bun.file(args.path).text()).replaceAll('/static/classic/dist/', '/dist/'), loader: 'ts',
    }));
    build.onResolve({ filter: /^\.\.?\// }, args => {
      if (args.path === '../ui/upload-transfers.js' && args.importer === resolve(root, piclawWebDir(root), 'web/src/components/workspace-explorer.ts')) {
        return { path: resolve(root, 'src/gi-workspace-transfers.ts') };
      }
      if (args.path === './post-runtime-safety.js' && args.importer === resolve(root, piclawWebDir(root), 'web/src/components/post.ts')) {
        return { path: resolve(root, 'src/gi-clipboard-safety.ts') };
      }
      const path = overlay.resolve(args.importer, args.path);
      return path ? { path } : undefined;
    });
  } };
}
