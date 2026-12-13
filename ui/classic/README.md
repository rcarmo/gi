# Gi Classic web UI

Gi owns the Classic web UI. The workbench uses Piclaw [v4.0.8](https://github.com/rcarmo/piclaw/releases/tag/v4.0.8) components with Gi’s existing HTTP and SSE services. Plan and Settings are Gi-backed tabs. Piclaw-only backend features are not required.

| Path | Contents |
|---|---|
| `src/` | Gi shell, API and host adapters, and component overrides |
| `piclaw/web-4.0.8/` | Pinned runtime source and styles, with `SOURCE` and `SHA256SUMS` |
| `scripts/piclaw-web.mjs` | Resolves imports to Gi overrides first and pinned Piclaw files otherwise |
| `static/` | Served assets, including generated `/dist/` bundles and vendored fonts and libraries |
| `embed.go` | `Static` and `ThemeCatalogue`, used by the Go web server |

From the repository root, run `make build-web` before compiling Gi. Bun resolves both the application and visual libraries from the pinned lockfiles. The build regenerates `static/dist/` rather than checking that directory into Git. Pele provides diagram rendering; Gi’s native tool and Codemode cards use their own projection.

Run `make bun-checks` and `make test-web-adapters` for source checks, then `make test-web-v4-visual` for the offline workbench fixture. See [visual verification](../../docs/implementation/web/piclaw-v4-visual-assessment.md#verification) for the fixture and snapshot update commands.

To update the upstream source, run `bun scripts/vendor-piclaw.mjs <piclaw-checkout> <tag> <version>` from `ui/classic/`. Review the incoming source and its checksums before changing Gi’s adapters. The [workspace API](../../docs/implementation/web/workspace-editor-acceptance.md) still requires loaded revision preconditions for writes and create-only copies.
