package turn

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rcarmo/go-ai/durable"
)

// ShellExecution is Pi's bashExecution session message after local execution.
type ShellExecution struct {
	Command, Output, FullOutputPath, FullOutputError string
	ExitCode                                         int
	Cancelled, Excluded                              bool
	StartedAt, EndedAt                               time.Time
}

// RecordShellExecution appends a single ! command result to model context. !!
// commands are intentionally view-only, matching Pi's excludeFromContext.
func (e *Engine) RecordShellExecution(ctx context.Context, sessionID string, result ShellExecution) error {
	if e == nil || e.durable == nil {
		return fmt.Errorf("durable shell context unavailable")
	}
	entryID := ""
	if !result.Excluded {
		session, err := e.store.GetSession(ctx, sessionID)
		if err != nil {
			return err
		}
		text := shellExecutionContextText(result)
		id, err := e.durable.AppendContext(ctx, sessionID, e.durableSessionChange(session), durable.EntryDraft{
			"kind": "gi.bash-execution",
			"model": []any{durable.JSON{
				"role":    "user",
				"content": []any{durable.JSON{"type": "text", "text": text}},
			}},
		})
		if err != nil {
			return err
		}
		entryID = durableEntryString(id)
	}
	viewID := "durable-local-shell-" + result.EndedAt.UTC().Format("20060102T150405.000000000Z")
	if entryID != "" {
		viewID = "durable-shell-" + entryID
	}
	payload := map[string]any{
		"kind": "bash_execution", "command": result.Command, "output": result.Output,
		"exit_code": result.ExitCode, "cancelled": result.Cancelled, "exclude_from_context": result.Excluded,
		"started_at": result.StartedAt.UTC().Format(time.RFC3339Nano), "ended_at": result.EndedAt.UTC().Format(time.RFC3339Nano),
	}
	if result.FullOutputPath != "" {
		payload["full_output_path"] = result.FullOutputPath
	}
	if result.FullOutputError != "" {
		payload["full_output_error"] = result.FullOutputError
	}
	if entryID != "" {
		payload["durable_entry"] = entryID
	}
	_, err := e.store.AddDurableViewMessage(ctx, viewID, sessionID, "bash_execution", result.Output, payload)
	return err
}

func shellExecutionContextText(result ShellExecution) string {
	var out strings.Builder
	fmt.Fprintf(&out, "Ran `%s`\n", result.Command)
	if strings.TrimSpace(result.Output) != "" {
		fmt.Fprintf(&out, "```\n%s\n```", result.Output)
	} else {
		out.WriteString("(no output)")
	}
	if result.Cancelled {
		out.WriteString("\n\n(command cancelled)")
	} else if result.ExitCode != 0 {
		fmt.Fprintf(&out, "\n\nCommand exited with code %d", result.ExitCode)
	}
	if result.FullOutputPath != "" {
		fmt.Fprintf(&out, "\n\n[Output truncated. Full output: %s]", result.FullOutputPath)
	} else if result.FullOutputError != "" {
		fmt.Fprintf(&out, "\n\n[Output truncated. Could not save the full output: %s]", result.FullOutputError)
	}
	return out.String()
}
