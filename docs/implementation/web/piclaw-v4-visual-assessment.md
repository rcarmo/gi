# Piclaw v4 visual and UX assessment

Gi can reach visual and interaction parity with Piclaw v4 without adding the new Piclaw v4 product features. The original blocker was Gi's 1,312-line `app.ts` overlay: it preserves the old three-screen shell and never mounts Piclaw v4's workbench sidebar, activity bar or status bar. The timeline, composer and menu components already use Piclaw-v4 source in an isolated build.

This assessment compares the current Gi pin, Piclaw `v3.3.4-ux` commit `78dcfa25838a152fdf936b864306b643b8d1cfbc`, with `v4.0.8` commit `bc948424b152c179753db7cbc1966b56695d7adb`. It covers presentation and interaction only. It does not propose Delegate, Goal, A2UI, subscription allowances, scheduled tasks or turn-activity APIs.

## Evidence

An isolated copy of `ui/classic` was re-vendored from Piclaw v4.0.8 without changing `tests/web-fixtures`. The v4 web source build reached only the Piclaw and Gi adapter boundary. The initial failures were concrete:

- six old anchored Gi patches no longer match `timeline-quick-actions.ts`, `timeline-menu.ts`, `editor-loader.ts`, `compose-box.ts`, `use-sse-connection.ts` or `markdown.ts`;
- the editor and workspace lazy-bundle URLs use Piclaw's `/static/classic/dist/` tree, while Gi serves the same assets from `/dist/`;
- v4 adds an explicit `workspace-tree`, `plan-pane`, `delegate-settings` and `goal-settings` bundle build;
- the Piclaw build now imports A2UI and turn-activity API names that Gi intentionally lacks;
- the old adapter exposes no v4 `createRootChatSession` or model-selection error helper.

A temporary visual build succeeded after disabling unsupported feature modules and mapping the existing Gi API. Desktop Chromium at 1280x900 and 390x844 then compared current Gi with that v4 candidate. The candidate exposed two facts that matter to the migration:

1. the v4 timeline and composer components render under Gi without backend expansion;
2. Gi's `app.ts` prevents the v4 workbench shell from appearing, so the v4 menu and CSS look only partially applied.

## Required UX changes

### 1. Replace the outer shell renderer

Port Piclaw's `ui/app-main-shell-render.ts` shape into Gi, while keeping Gi's state, SSE projection and approval logic in adapters.

Required visible result:

- 48 px activity rail at the far left;
- side bar for Sessions or Explorer;
- collapsible side bar, with a drawer on narrow screens;
- chat and editor/viewer panes in the remaining work area;
- 24 px bottom status bar;
- system meters in the side-bar footer when open, otherwise in the status bar;
- one shell state for Sessions, Explorer and Plan instead of the current independent menu and side drawer behaviour.

The main CSS contract is Piclaw's new `layout-three-pane.css`: 1,477 lines covering wide layout at `min-width: 1024px` and landscape orientation, drawer layout below 1024 px or in portrait, and phone composer/status-bar rules below 640 px.

The migration should replace the render section of `ui/classic/src/app.ts`; it should not rewrite Gi's session projection, turn event handling or store access. That file should be split into state adapters and a small renderer call rather than extended further.

### 2. Adopt the v4 menu and activity model

The v4 menu groups commands under View, Open in tab, Workspace and Language. It removes Gi's old flat menu and exposes these workbench actions:

- Sessions;
- Explorer;
- Plan;
- System meters;
- Activity bar;
- Terminal and VNC as tab actions;
- workspace refresh, reindex and hidden-file controls;
- Settings;
- language.

Gi already supports the Terminal, VNC, workspace, plan, settings and language operations. The change is command placement, icons, check states, keyboard hints and drawer behaviour. It does not require new service features.

### 3. Move Plan and Settings into the work area

Piclaw v4 opens Plan and Settings as tabs rather than as a backdrop dialog or a permanently docked Gi panel.

Gi already has plan storage and settings panels, so the adapter work is:

- map `plan-pane.ts` from `/agent/plan` to Gi's session-plan API;
- retain Gi's current plan fields and guard rails;
- mount the existing Gi settings categories inside the v4 settings pane;
- omit v4 Delegate and Goal setting panes;
- keep `/theme`, keychain, provider and authentication controls unchanged behind the existing Gi services.

No new plan model, agent or provider feature is required.

### 4. Use the v4 Explorer presentation

Piclaw v4 replaces its previous file tree with `@pierre/trees`. Gi's workspace index, upload, rename, open and hidden-file behaviour already exists.

Required work:

- add the lazy `workspace-tree.bundle.js` build entry;
- adapt Pierre's path model to Gi's existing tree response;
- retain keyboard navigation, filtering, rename, open, hidden-file toggle and drag-to-move behaviour already implemented by the chosen Gi controls;
- keep the current Gi upload endpoint and conflict/revision guard;
- keep the current upload limit and workspace security checks.

This is a renderer and adapter change, not a new indexing feature.

### 5. Align composer and mobile behaviour

Piclaw v4 moves the session pill into the footer before submission controls. The v4 composer uses the full input-row width, wraps long links without horizontal overflow, caps textarea height by the visual viewport and scrolls the draft internally.

Gi needs the new `compose-box` anchors and the v4 status-bar slot. The current Gi patch scripts for compose focus, popup key ownership and resize should be rewritten against v4 source or removed if the native v4 implementation now owns the behaviour.

Keep Gi's existing queue, media, voice, plan and model controls. Do not add Piclaw-only controls when Gi has no equivalent service.

### 6. Keep unsupported message types invisible

The v4 web graph can import A2UI and durable turn-activity code. Gi does not need either for visual parity.

The build should explicitly exclude or stub these modules:

- A2UI renderer, function calls and TOTP dialog;
- subscription allowances;
- Delegate and Goal panels;
- durable `getTurnActivity`, `abortAgentTool` and image-step views.

Keep Gi's existing tool cards, media, Codemode cards and error states. The v4 card presentation can be used for shared message types; unsupported message types should not create empty buttons or 404 requests.

## Library changes

Piclaw v4's web-facing dependency changes are:

| Library | Piclaw v3 | Piclaw v4 | Gi action for visual parity |
| --- | --- | --- | --- |
| `preact` | 11.0.1 | 11.3.0 | Upgrade. |
| `marked` | 18.1.0 | 18.4.0 | Upgrade when the v4 message renderer is adopted. |
| `katex` | 0.19.0 | 0.19.1 | Optional patch upgrade; Gi is already on 0.19.1. |
| `htm` | 3.1.1 | 3.1.1 | No change. |
| `@pierre/trees` | absent | 1.1.1 | Add if the v4 Explorer presentation is adopted. |
| `pele` | absent | 1.13.0 | Add only if v4 diagram styling is adopted. |
| `beautiful-mermaid` | 1.1.3 | absent | Retire with the old diagram path. |
| `adaptivecards` | 3.0.6 | absent | Retire from the Classic graph; keep Gi-native card projection. |
| `@a2ui/web_core` | absent | 0.15.0 | Do not add. Exclude the A2UI path in Gi. |
| `@a2ui/agent` | absent | 0.1.0 | Do not add. It is not visual-shell work. |
| `zod` | absent | 4.6.7 | Add only if a retained v4 shared module requires it. Do not pull it in for hidden A2UI paths. |

Piclaw also updates `chart.js` and `d3` for other visual components. Gi does not need to take either update unless one of Gi's retained visual components imports it.

## Replace the fixtures-vibes dependency

The fixtures submodule is no longer useful as the owner of Gi's UI. Move the owned Classic UI and static embed package into Gi, for example:

```text
ui/classic/
  src/
  static/
  scripts/
  embed.go
  package.json
  theme-catalogue.json
```

Then update the two Go imports in `internal/web/server.go` and `internal/web/theme_command.go` and remove the `references/fixtures-vibes` Git submodule. Keep the compatibility corpus as tracked files in `tests/web-fixtures/`.

Replace the submodule test system with a Gi-owned Playwright fixture:

- deterministic local provider and SSE responses;
- seeded sessions for empty chat, normal chat, tool output, failed turn, attachments and plan;
- seeded workspace tree and file fixture;
- 390x844 and 1280x900 viewports;
- dark, light and terminal-derived themes;
- interaction tests for the activity rail, Sessions, Explorer, Plan, Settings, menu, composer, tab strip and resize;
- screenshot baselines for the shell, open side bar, menu, session picker, plan tab, Explorer, settings, normal timeline and mobile composer;
- explicit tests for no horizontal overflow and keyboard focus;
- an allowlist of known unsupported visual states instead of shared Piclaw feature skips.

The existing `tests/ux/server/main.go`, deterministic provider and Playwright installation are suitable starting points. The new suite should assert Gi's services and accessibility; it should not reproduce all Piclaw acceptance scenarios.

## Build migration

The Gi build should keep the UI source pinned, but own the pin in its own repository. The v4 layout requires these explicit lazy entries in addition to `app.bundle` and `editor.bundle`:

- `workspace-tree.bundle.js`;
- `plan-pane.bundle.js` for the existing Gi plan API;
- no Delegate or Goal bundles;
- existing vendor bundles for CodeMirror, marked and KaTeX;
- the chosen diagram bundle after deciding between Gi's current renderer and Pele.

Replace brittle string-anchor patches where possible. API differences should live in typed Gi adapters; source patches should be limited to asset URL or runtime integration points.

## Risk order

1. `app.ts` is the critical dependency. Porting individual v4 components before replacing the shell gives partial visuals and repeated maintenance work.
2. Piclaw v4's new lazy modules must be built and routed from `/dist/`; otherwise Explorer loads a 404.
3. V4 Settings and Plan are pane/tab surfaces. Hiding the old modal while retaining the old API produces an unusable half-migration.
4. The session side bar needs a stable Gi session inventory contract; it must not depend on the legacy browser session picker.
5. A2UI and turn-activity imports must be excluded at the build graph, not merely left to fail at runtime.
6. Existing Gi UI patches currently cover six moved source anchors. They need deletion, replacement or an adapter-level API rather than another set of string replacements.

## Acceptance

Visual/UX parity is achieved when the Gi-owned fixture suite verifies:

- the v4 workbench shell at 1280x900 and 390x844;
- Sessions and Explorer in the same side bar, with keyboard and pointer navigation;
- Plan and Settings as work-area tabs;
- the reorganised menu with working shortcuts and check states;
- the v4 status bar and meter placement;
- the mobile composer with full-width textarea and footer session pill;
- no 404, uncaught error or horizontal overflow for empty, populated, tool, error and workspace states;
- dark/light theme and custom Gi appearance controls;
- no new Piclaw-only service requirement.

## Verification

`make test-web-v4-visual` builds Gi, starts a loopback-only provider and Gi instance in tmux, and runs five Chromium tests serially. It seeds a workspace file and isolated sessions for a completed response, a tool call, a failed turn and an empty conversation. The tests cover the activity rail, Explorer, Plan, Settings, menu, mobile drawer and composer. They check draft retention, that opening a file does not attach it automatically, and that scripts, CSS and fonts load without browser errors.

The nine Linux Chromium baselines live in `tests/web-v4-visual/snapshots/chromium/`, including light and dark allowance views. Provider and meter values are deterministic; temporary workspace paths and build IDs are replaced in screenshots. Update baselines only after inspecting the differences:

```sh
make test-web-v4-visual
make test-web-v4-visual PLAYWRIGHT_ARGS=--update-snapshots
```

Use a writable `PLAYWRIGHT_BROWSERS_PATH`, or leave it unset to use Gi’s project scratch cache. The test stops both fixture processes when finished. Results go to the run’s `results/web-v4-visual` directory.

The functional `make test-ux` suite is separate. It now runs the durable engine with a loopback provider instead of the retired `test-model` sentinel. Conversation projection fixtures seed only the test application view; the browser recovery checks use real failed streams and queued turns. Closed and interrupted checkpoint boundaries remain covered by the Go durability tests. Chromium and WebKit HTTP-delivery cases bypass host proxies so they still exercise an actual insecure origin.

## Follow-up: live meters and allowances

The file tree is rendered by `@pierre/trees` via Piclaw’s `workspace-tree/pierre-tree.ts`; Gi supplies its workspace API, including lazy subtree loading.

The resource panel polls Gi’s `/api/system-metrics` while visible. On Linux it reports CPU, RAM, process RSS, swap, buffer cache and I/O pressure where available. PSI is time stalled, not device utilisation. The panel follows the sidebar on desktop and the status bar when the drawer is closed. `make test-ux PLAYWRIGHT_ARGS="--grep 'System meters'"` uses the real local API; the screenshot fixtures use deterministic readings.

The allowances panel and pacing helpers come from [Piclaw `29d7f1ef5`](https://github.com/rcarmo/piclaw/tree/29d7f1ef53c37aa784a82c13c5230763c2adfd42). Gi’s server adapts the account responses for Anthropic, ChatGPT/Codex OAuth, GitHub Copilot, OpenCode Go, Radius and xAI. Only a same-origin signed-in browser owner can query them. Browser clients receive normalised limits and balances, never tokens or raw provider responses. The server uses fixed account endpoints, refuses redirects, backs off on rate limiting and invalidates cached data when credentials change. The account reads do not submit prompts. Providers can change or deny usage access; Gi shows unavailable or stale data rather than estimating missing limits from local token totals.

The Playwright allowance fixture stubs the upstream data. It checks that the charts render and that meter strokes and allowance text contrast with their backgrounds in light and dark themes. Chart strokes use Gi theme colors adjusted to at least 3:1 contrast; the small pace labels use 4.5:1. Go tests cover response normalisation, cache rotation, redirects and the owner-only route without contacting real accounts.
