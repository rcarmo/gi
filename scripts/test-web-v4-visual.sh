#!/usr/bin/env bash
set -euo pipefail
source "$(dirname "$0")/project-test-env.sh"

state="$GI_TEST_RUN_ROOT/tests/web-v4-visual"
gi_test_path "$state"
mkdir -p "$state/agent" "$state/workspace" "$state/home"
printf '# Fixture workspace\n\nOpened from Explorer.\n' > "$state/workspace/README.md"
port=${GI_VISUAL_PORT:-19118}
provider="gi-v4-visual-provider-$$"
server="gi-v4-visual-server-$$"
bin="${GI_BINARY:?set GI_BINARY to the Gi executable}"
origin="http://127.0.0.1:$port"

cleanup() {
  tmux kill-session -t "$server" 2>/dev/null || true
  tmux kill-session -t "$provider" 2>/dev/null || true
}
trap cleanup EXIT

wait_for() {
  for _ in {1..120}; do if "$@"; then return; fi; sleep .1; done
  echo "Timed out: $*" >&2
  cat "$state/gi.log" 2>/dev/null >&2 || true
  return 1
}

post() { curl --fail-with-body -sS -H "Origin: $origin" -H 'Content-Type: application/json' --data "$2" "$origin$1"; }

tmux new-session -d -s "$provider" "exec bun '$GI_SCRIPT_ROOT/scripts/durable-test-provider.ts' '$state'"
wait_for test -s "$state/provider-port"
provider_port=$(cat "$state/provider-port")
cat > "$state/agent/models-store.json" <<JSON
{"openai":{"models":[{"id":"web-v4-visual-fixture","name":"web-v4-visual-fixture","provider":"openai","api":"openai-completions","baseUrl":"http://127.0.0.1:$provider_port","contextWindow":8192,"maxTokens":256,"input":["text"]}]}}
JSON
cat > "$state/agent/auth.json" <<'JSON'
{"openai":{"type":"api_key","key":"fixture-only"}}
JSON
cat > "$state/agent/settings.json" <<'JSON'
{"retry":{"enabled":false},"defaultProvider":"openai","defaultModel":"web-v4-visual-fixture"}
JSON

tmux new-session -d -s "$server" "exec env HOME='$state/home' GI_CODING_AGENT_DIR='$state/agent' PI_CODING_AGENT_DIR='$state/agent' GOMAXPROCS=2 GOMEMLIMIT=500MiB '$bin' -web -bind 127.0.0.1 -port $port -workspace '$state/workspace' -db '$state/gi.db' -model openai/web-v4-visual-fixture -log-file '$state/gi.log'"
ready() { curl -fsS "$origin/api/sessions" >/dev/null 2>&1; }
wait_for ready

create_session() {
  post /api/sessions "$(jq -nc --arg title "$1" '{title:$title}')" | jq -er .id
}

send_prompt() {
  local id=$1 prompt=$2 expected=$3 turn_id status
  turn_id=$(post "/api/sessions/$id/prompt" "$(jq -nc --arg prompt "$prompt" '{prompt:$prompt}')" | jq -er .turn_id)
  for _ in {1..120}; do
    status=$(curl -fsS "$origin/api/sessions/$id/turns" | jq -r --arg id "$turn_id" '.turns[] | select(.id==$id) | .status')
    case "$status" in completed|failed|aborted) break;; esac
    sleep .1
  done
  if [[ "$status" != "$expected" ]]; then
    echo "Expected $expected for '$prompt', got '${status:-no status}'" >&2
    return 1
  fi
}

main=$(create_session '@v4-visual-main')
plan=$(create_session '@v4-visual-plan')
error=$(create_session '@v4-visual-error')
send_prompt "$main" 'Visual fixture prompt' completed
send_prompt "$main" 'Verify durable tool' completed
send_prompt "$error" 'Fail visual fixture' failed

[[ ${1:-} == -- ]] && shift

GI_TEST_URL="$origin" \
GI_VISUAL_MAIN_SESSION="$main" \
GI_VISUAL_PLAN_SESSION="$plan" \
GI_VISUAL_ERROR_SESSION="$error" \
"$GI_SCRIPT_ROOT/scripts/run-playwright.sh" test -c playwright.v4-visual.config.ts "$@"
