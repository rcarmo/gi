#!/usr/bin/env bash
set -euo pipefail
source "$(dirname "$0")/project-test-env.sh"
state="$GI_TEST_RUN_ROOT/tests/durable-tui"
gi_test_path "$state"
mkdir -p "$state/agent" "$state/workspace" "$state/home"
provider="gi-durable-fixture-$$"
terminal="gi-durable-terminal-$$"
bin="${GI_BINARY:?set GI_BINARY to the Gi executable}"
cleanup() {
    tmux kill-session -t "$terminal" 2>/dev/null || true
    tmux kill-session -t "$provider" 2>/dev/null || true
}
trap cleanup EXIT

wait_for() {
    for _ in {1..100}; do if "$@"; then return; fi; sleep .1; done
    printf 'Timed out: %s\n' "$*" >&2
    cat "$state/pane.txt" "$state/gi.log" 2>/dev/null >&2 || true
    return 1
}

tmux new-session -d -s "$provider" "exec bun '$GI_SCRIPT_ROOT/scripts/durable-test-provider.ts' '$state'"
wait_for test -s "$state/provider-port"
port=$(cat "$state/provider-port")
cat > "$state/agent/models-store.json" <<JSON
{"openai":{"models":[{"id":"durable-pty-fixture","name":"durable-pty-fixture","provider":"openai","api":"openai-completions","baseUrl":"http://127.0.0.1:$port","contextWindow":8192,"maxTokens":256,"input":["text"]}]}}
JSON
printf '%s\n' '{"openai":{"type":"api_key","key":"dummy-loopback-fixture"}}' > "$state/agent/auth.json"
printf '%s\n' '{"app.model.select":"alt+m","tui.editor.cursorLeft":"alt+h"}' > "$state/agent/keybindings.json"

start_tui() {
    tmux new-session -d -s "$terminal" -x 110 -y 34 "exec env HOME='$state/home' GI_CODING_AGENT_DIR='$state/agent' PI_CODING_AGENT_DIR='$state/agent' TERM=xterm-256color GOMAXPROCS=2 GOMEMLIMIT=500MiB '$bin' -workspace '$state/workspace' -db '$state/gi.db' -model openai/durable-pty-fixture -log-file '$state/gi.log'"
}
shows() {
    tmux capture-pane -pt "$terminal" > "$state/pane.txt" 2>/dev/null && grep -Fq "$1" "$state/pane.txt"
}
shows_output() {
    tmux capture-pane -pt "$terminal" > "$state/pane.txt" 2>/dev/null && grep -Eq "^ *$1[[:space:]█│]*$" "$state/pane.txt"
}
exited() { ! tmux has-session -t "$terminal" 2>/dev/null; }

start_tui
wait_for shows 'durable-pty-fixture'
tmux send-keys -t "$terminal" M-m
wait_for shows 'Scope: all'
tmux send-keys -t "$terminal" Escape
tmux send-keys -t "$terminal" Tab
# Change padding from the actual settings selector, then verify the unpadded
# reply on both the live screen and the reopened session.
tmux send-keys -t "$terminal" -l '/settings'
tmux send-keys -t "$terminal" Enter
wait_for shows 'Output padding'
tmux send-keys -t "$terminal" -l 'output padding'
wait_for shows 'Horizontal padding for messages'
tmux send-keys -t "$terminal" Enter
padding_saved() { grep -Eq '"outputPad"[[:space:]]*:[[:space:]]*0' "$state/workspace/.pi/settings.json" 2>/dev/null; }
wait_for padding_saved
tmux send-keys -t "$terminal" Escape
tmux send-keys -t "$terminal" Tab
reply_unpadded() {
    tmux capture-pane -pt "$terminal" > "$state/pane.txt" 2>/dev/null && grep -q '^Durable terminal answer\.' "$state/pane.txt"
}
tmux send-keys -t "$terminal" -l 'Verify durable terminal'
tmux send-keys -t "$terminal" Enter
wait_for reply_unpadded
tmux send-keys -t "$terminal" C-d
wait_for exited
start_tui
wait_for reply_unpadded
[[ $(cat "$state/requests") == 1 ]]
tmux send-keys -t "$terminal" -l 'Verify durable tool'
tmux send-keys -t "$terminal" Enter
wait_for shows 'Durable tool answer.'
tmux send-keys -t "$terminal" C-d
wait_for exited
start_tui
wait_for shows 'Durable tool answer.'
tmux send-keys -t "$terminal" C-o
wait_for shows 'Durable tool output.'
[[ $(cat "$state/requests") == 3 ]]
tmux send-keys -t "$terminal" -l "!printf durable-shell-context"
tmux send-keys -t "$terminal" Enter
wait_for shows_output 'durable-shell-context'
tmux send-keys -t "$terminal" -l "!!printf durable-shell-hidden"
tmux send-keys -t "$terminal" Enter
wait_for shows_output 'durable-shell-hidden'
tmux send-keys -t "$terminal" -l 'Check durable shell context'
tmux send-keys -t "$terminal" Enter
wait_for shows 'Durable shell context retained.'
tmux send-keys -t "$terminal" C-d
wait_for exited
start_tui
wait_for shows 'Durable shell context retained.'
wait_for shows_output 'durable-shell-context'
wait_for shows_output 'durable-shell-hidden'
[[ $(cat "$state/requests") == 4 ]]
tmux send-keys -t "$terminal" -l '/clone'
tmux send-keys -t "$terminal" Enter
wait_for shows 'cloned to @'
tmux send-keys -t "$terminal" -l 'Verify durable clone'
tmux send-keys -t "$terminal" Enter
wait_for shows 'Durable clone kept context.'
tmux send-keys -t "$terminal" -l 'Abort durable PTY'
tmux send-keys -t "$terminal" Enter
wait_for test -s "$state/streaming"
tmux send-keys -t "$terminal" Escape
wait_for test -s "$state/aborted"
[[ $(cat "$state/requests") == 6 ]]
[[ ! -e "$state/gi.db" && -s "$state/gi.db.durable-turns.sqlite" && -s "$state/gi.db.durable-view.sqlite" ]]
printf 'Durable PTY settings, shell context, prompt/tool output, reopen, clone and Escape abort passed\n'
