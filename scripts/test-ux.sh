#!/usr/bin/env bash
set -euo pipefail
source "$(dirname "$0")/project-test-env.sh"

state="$GI_TEST_RUN_ROOT/instance"
gi_test_path "$state"
mkdir -p "$state/agent" "$state/home" "$state/workspace/.pi" "$state/workspace/.piclaw" "$TEST_RESULTS"
port=${GI_FUNCTIONAL_PORT:-19090}
origin="http://127.0.0.1:$port"
server_pid= provider_pid=
cleanup() {
  if [[ -n "$server_pid" ]]; then kill "$server_pid" 2>/dev/null || true; wait "$server_pid" 2>/dev/null || true; fi
  if [[ -n "$provider_pid" ]]; then kill "$provider_pid" 2>/dev/null || true; wait "$provider_pid" 2>/dev/null || true; fi
  rm -rf -- "$state"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# These tests use only their own loopback or container-local addresses. Host
# egress proxies must not intercept the deliberately insecure HTTP origin.
unset http_proxy https_proxy all_proxy HTTP_PROXY HTTPS_PROXY ALL_PROXY
export NO_PROXY='*' no_proxy='*'
export HOME="$state/home" GI_CODING_AGENT_DIR="$state/agent" PI_CODING_AGENT_DIR="$state/agent"

bun "$GI_SCRIPT_ROOT/scripts/functional-test-provider.ts" "$state" >"$state/provider.log" 2>&1 &
provider_pid=$!
for _ in {1..100}; do test -s "$state/provider-port" && break; kill -0 "$provider_pid" || break; sleep .1; done
if [[ ! -s "$state/provider-port" ]]; then cat "$state/provider.log" >&2; exit 1; fi
provider_port=$(cat "$state/provider-port")
cat > "$state/agent/models-store.json" <<JSON
{"openai":{"models":[{"id":"test-model","name":"test-model","provider":"openai","api":"openai-completions","baseUrl":"http://127.0.0.1:$provider_port","contextWindow":8192,"maxTokens":256,"input":["text","image"]}]}}
JSON
printf '%s\n' '{"openai":{"type":"api_key","key":"browser-fixture-only"}}' > "$state/agent/auth.json"
printf '%s\n' '{"defaultProvider":"openai","defaultModel":"test-model","retry":{"enabled":false}}' > "$state/agent/settings.json"
printf '%s\n' '{"assistant":{"assistantName":"Gi Test"},"user":{"userName":"Test User"}}' > "$state/workspace/.piclaw/config.json"
printf '%s\n' '{"defaultProvider":"openai","defaultModel":"test-model","defaultThinkingLevel":"low","enabledModels":["openai/test-model"],"agents":{"list":[{"id":"web","name":"Gi Test","default":true,"model":"test-model"}]}}' > "$state/workspace/.pi/settings.json"

"${GI_BINARY:?set GI_BINARY to the Gi executable}" -web -bind 127.0.0.1 -port "$port" -model openai/test-model \
  -db "$state/gi.db" -workspace "$state/workspace" -log-file "$state/gi.log" >"$state/process.log" 2>&1 &
server_pid=$!
ready=0
for _ in {1..150}; do
  kill -0 "$server_pid" || break
  if curl -fsS "$origin/api/sessions" >/dev/null 2>&1; then ready=1; break; fi
  sleep .1
done
if [[ $ready != 1 ]]; then cat "$state/process.log" "$state/gi.log" 2>/dev/null >&2 || true; exit 1; fi

GI_TEST_URL="$origin" GI_TEST_DB="$state/gi.db" "$GI_SCRIPT_ROOT/scripts/run-playwright.sh" test \
  --reporter=line --output="$TEST_RESULTS/playwright" "$@"
