import { readFileSync, mkdirSync } from 'node:fs';
import { join } from 'node:path';

/** Refuse stale installed packages when regenerating the current Pi goldens. */
export function requirePi150(root, packages) {
    return requirePiReference(root, packages, '1.5.0');
}

export const piTUIReferenceVersion = process.env.PI_TUI_REFERENCE_VERSION || '1.10.0';

export function requirePiReference(root, packages, version = piTUIReferenceVersion) {
    for (const name of packages) {
        const pkg = JSON.parse(readFileSync(join(root, name, 'package.json'), 'utf8'));
        if (pkg.name !== name || pkg.version !== version) {
            throw new Error(`Expected ${name}@${version}; provide its published node_modules directory`);
        }
    }
}
export function goldenPath(name) {
    const dir = process.env.PI_GOLDEN_OUTPUT_DIR || 'internal/tui/testdata';
    mkdirSync(dir, { recursive: true });
    return join(dir, name);
}
