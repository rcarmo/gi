# Pi 1.10.0 TUI parity

The terminal target is the interactive behavior of the published `@earendil-works/pi-coding-agent@1.10.0` and `@earendil-works/pi-tui@1.10.0`. Gi keeps its own durable storage; this comparison does not add legacy-session migration or a fallback turn engine.

`make test-tui-pi1100-reference` installs the exact packages in an isolated directory. Reference generators reject a different package identity or version, and the target diffs regenerated fixtures without changing the checkout or the user's Pi installation.

## Acceptance coverage

| Surface | Evidence |
| --- | --- |
| Navigation, editor and autocomplete | Pinned source goldens cover platform keys, word movement, kills, undo, jump, transcript navigation, scrolling, slash completion and scoped models. Go tests replay the Pi key stream and compare text, cursor and layout. `editorPaddingX` has pixel-row and cursor golden coverage at narrow widths. |
| Configurable keybindings | Gi reads Pi's user `keybindings.json`; string, list and disabled bindings work. The parser covers modifiers and Pi key names, supports the editor, app actions, slash/settings/model selectors, and reports malformed JSON. `/reload` falls back to default bindings with a warning. PTY and native tests exercise a custom model-selector binding. |
| Settings selector | The selector golden is generated from Pi's real `SettingsSelectorComponent`, filtered to Gi's implemented rows, and compared at 50 and 80 columns. Covered settings include auto-compaction, editor/output padding, autocomplete rows, steering/follow-up modes, trust default/decision, double Escape, search and theme, fullscreen exit/scrollbar/copy, wheel scrolling and TUI mode. |
| Fullscreen output | Pi's scrollbars now use go-tui's auto/forced/hidden modes. Drag selection honors `fullscreenCopyOnSelect`. Exit output can print the transcript or a resume hint. |
| Shell context | `!` runs locally and appends Pi's `Ran <command>` user-context form. `!!` is rendered and persisted but excluded from context. Escape cancels the process. Native durable PTY verifies both forms, provider visibility, no provider request for execution, reopen, and repeat-free context. |
| Trust and resources | `/trust` opens the Pi decision selector and writes Pi-compatible `trust.json`. Saved path decisions inherit through parent folders, `never` suppresses project settings/discovery/MCP, and the default trust setting is read with Pi's values. |
| Durable session flow | Native PTY covers prompt/tool output, repeated reopen without another provider request, clone with model context, custom settings and Escape abort. Import reconstructs the reduced provider context, including tool calls, tool results, shell executions, compaction summary and durable fork boundaries. Unit tests cover session reset, fork, manual compaction, queue modes and repeat-free recovery. |
| Rendering | Tool, shell, file diff, Codemode, Markdown/table, theme, selection, clipboard, search, branch summary and compaction renderers retain focused native and PTY tests. The shared go-tui gate also covers the forced scrollbar path. |

## Remaining platform-specific verification

- Physical terminal emulators can differ in OSC 52, OSC 8, Kitty keyboard negotiation, IME placement, images and mouse reporting. Gi keeps protocol-byte and PTY tests; these do not prove behavior on every emulator.
- The `/bug` command remains a deliberately local diagnostic preview rather than uploading a report to Pi's developers. `/share` uploads a secret GitHub gist; Radius is not a Gi destination. Gi-only service boundaries do not replace Pi UI behavior, but these network products are not terminal interactions.

Gi-specific commands remain listed after Pi's built-ins. A passing reference or PTY test is treated as acceptance for the terminal workflow it exercises; an unverified emulator claim is not inferred from it.
