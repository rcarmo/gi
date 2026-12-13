package turnruntime

import (
	"context"

	"github.com/rcarmo/go-ai/durable"
)

// AppendContext records a provider-context entry without launching a turn. The
// conversation commit is the authority; callers project the returned ID into
// their disposable view afterwards.
func (r *Runtime) AppendContext(ctx context.Context, key string, change durable.AgentChange, draft durable.EntryDraft) (durable.ID, error) {
	conversation, err := r.Session(ctx, key, change)
	if err != nil {
		return 0, err
	}
	value, err := conversation.Commit(ctx, func(tx *durable.Tx) (any, error) {
		entry, err := tx.AppendEntry(conversation.ID(), draft)
		if err != nil {
			return nil, err
		}
		return entry.ID, nil
	})
	if err != nil {
		return 0, err
	}
	return value.(durable.ID), nil
}
