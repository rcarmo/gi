# Frozen Classic compliance fixtures

The shared catalogue and runner come from [fixtures-vibes `b52c149`](https://github.com/rcarmo/fixtures-vibes/tree/b52c14942406d59552a6b64fbfcb5b83de475b9a). Gi tracks them here rather than loading a Git submodule. The lifecycle and report entry points use Gi’s test scratch directory.

Run `make fixtures-vibes` for the six-project matrix, or `make fixtures-vibes-focused FIXTURES_SPEC_ARGS='--project=chromium-phone --grep @ux-shell-006'` for a smoke check. These compatibility tests do not replace the Gi-owned `make test-web-v4-visual` fixture.
