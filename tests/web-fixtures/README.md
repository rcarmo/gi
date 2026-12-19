# Piclaw v4 workbench compliance fixtures

Gi keeps the fixtures-vibes catalogue and stable scenario IDs pinned from `b52c149`, but this copy states the accepted Piclaw v4.0.8 surface. Settings and Plan are work-area tabs, Explorer is a native side-bar view, and terminal/VNC launchers keep their v4 labels. The profile records that UI generation explicitly so a v3 modal assertion cannot silently pass as v4 coverage.

Run `make fixtures-vibes` for the six-project matrix, or `make fixtures-vibes-focused FIXTURES_SPEC_ARGS='--project=chromium-phone --grep @ux-shell-006'` for a smoke check. The shared specs and Gherkin use the v4 workbench vocabulary while preserving scenario IDs: Settings is a work-area tab, Explorer is the workspace side-bar view, Plan is a tab, and files open through the native tab strip. Keep `make test-web-v4-visual` as the owned screenshot and contrast gate; the compatibility suite exercises the same UI through the public fixture provider.
