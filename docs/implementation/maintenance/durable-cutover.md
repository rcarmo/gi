# Durable turn cutover

The `gi` executable opens go-ai v1.10.0 Durable for terminal and web turns. It stops if it cannot open the journal. `-db` is the base filename for two new files:

| File | Contents |
| --- | --- |
| `<db>.durable-turns.sqlite` | Authoritative conversations, submissions, model turns and tool receipts |
| `<db>.durable-view.sqlite` | Gi session and message views, settings, and pending frontend input |

Gi leaves the old database untouched and does not import it. The journal requires one writer, so a local TUI and a web server must use different databases if they run at the same time.

The view reattaches to confirmed submissions by turn ID on startup. It projects assistant answers and tool receipts by journal entry ID, so reopening does not add duplicates. Pending steering stays in the view until the journal accepts it. The journal records tool intent after Gi's approval hooks allow it.

Clones and forks preserve journal history. Session imports seed visible user and assistant messages, and context reset changes the durable conversation head. Side prompts run as tool-free durable forks.

Pi's coding tools and native Codemode run in the durable registry, along with discovered MCP tools, MCP resource tools, and Gi's skills, messages and plan tools. The Copilot adapter resolves the endpoint from the account credentials; it rejects a refresh that changes the endpoint mid-attempt.

## Remaining parity work

- Port the remaining Gi-specific tool registrations and settings. Imports restore user and assistant text; imported tool history and attachments do not yet populate the provider context.
- Port the older engine regression fixtures before deleting their runtime. `go tool nm` on the `gi` executable does not list the legacy turn loop or fixture constructor.
- Run the broader Pi v1.10.0 parity matrix beyond the published reference checks and the durable PTY workflow.

## Local verification

- `make -o build-web test-tui-durable-pty` verifies a prompt, native tool output, repeat-free reopen, clone with retained context, and Escape abort using a loopback provider. `-o build-web` leaves the existing fixture bundle untouched.
- `make test-tui-pi1100-reference` regenerates navigation, editor keys, hotkeys and scoped model references from exact published Pi packages and compares them with the checked-in fixtures.
- `make test TEST_PKGS='./internal/turn ./internal/turnruntime' TEST_RUN='TestDurableEngine|TestJournalReopensWithoutRepeatingGenerationOrTool'` checks steering, approval, side prompts and repeat-free reattachment.

In a 4 GiB workspace, run Go checks serially with `GOMAXPROCS=2 GOMEMLIMIT=1450MiB GOGC=45 GOFLAGS=-p=1`. Do not run full Gortex semantic indexing concurrently with verification.
