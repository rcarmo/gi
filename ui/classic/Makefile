# Gi-owned Classic web UI.
BUN ?= bun
.PHONY: deps build test check check-revisions check-release

deps:
	$(BUN) install --frozen-lockfile

build: deps
	$(BUN) run build.js

test: deps
	$(BUN) test ./tests/unit/

check: deps
	$(BUN) run scripts/check-hook-tdz.ts

check-revisions: deps
	$(BUN) run scripts/check-revision-browser.ts

check-release: deps
	$(BUN) run scripts/check-release-browser.ts
