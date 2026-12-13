package turn

import (
	"context"
	"fmt"
	"strings"

	goai "github.com/rcarmo/go-ai"
	"github.com/rcarmo/go-ai/durable"
)

// projectDurableActivity replays only the journal entries between a request
// and its final answer. Each page is bounded, and stable entry IDs make a
// second pass after a restart safe.
func (r *sessionRunner) projectDurableActivity(ctx context.Context, run *preparedTurnRun, conversation *durable.ConversationHandle, settled durable.SubmissionRecord) error {
	if settled.Entry == 0 || settled.Answer <= settled.Entry {
		return nil
	}
	query := durable.EntryQuery{Conversation: conversation.ID(), MinEntryID: settled.Entry + 1, MaxEntryID: settled.Answer - 1, Order: durable.Ascending}
	var cursor durable.Cursor
	for {
		var page durable.Page[durable.Entry]
		if _, err := conversation.Commit(ctx, func(tx *durable.Tx) (any, error) {
			var err error
			page, err = tx.ScanEntries(query, 32, cursor)
			return nil, err
		}); err != nil {
			return err
		}
		for _, entry := range page.Items {
			for position, message := range entry.Model {
				role, text, payload := durableActivityMessage(message)
				if role == "" {
					continue
				}
				payload["turn_id"], payload["agent_id"] = run.turnID, run.agentID
				payload["durable_entry"] = durableEntryString(entry.ID)
				id := fmt.Sprintf("durable-activity-%020d-%02d", entry.ID, position)
				if _, err := r.store.AddDurableViewMessage(ctx, id, run.sessionID, role, text, payload); err != nil {
					return err
				}
			}
		}
		cursor = page.Next
		if cursor == nil {
			return nil
		}
	}
}

func durableActivityMessage(message durable.MessageReceipt) (role, text string, payload map[string]any) {
	var body strings.Builder
	var calls []map[string]any
	for _, block := range message.Content {
		switch block.Type {
		case "text":
			body.WriteString(block.Text)
		case "toolCall":
			calls = append(calls, map[string]any{"id": block.ID, "name": block.Name, "arguments": block.Arguments, "argumentsError": block.ArgumentsError})
		}
	}
	text = body.String()
	switch {
	case message.Role == goai.RoleAssistant && len(calls) != 0:
		return "assistant", text, map[string]any{"kind": "tool_calls", "tool_calls": calls, "display_text": text}
	case message.Role == goai.RoleToolResult:
		return "tool_result", text, map[string]any{
			"kind": "tool_result", "tool_name": message.ToolName, "tool_call_id": message.ToolCallID,
			"is_error": message.IsError, "details": message.Details, "provider_content_blocks": message.Content,
		}
	default:
		return "", "", nil
	}
}
