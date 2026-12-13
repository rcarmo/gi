package turn

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/rcarmo/gi/internal/inference"
	"github.com/rcarmo/gi/internal/store"
	goai "github.com/rcarmo/go-ai"
	"github.com/rcarmo/go-ai/durable"
)

func (e *Engine) durableSessionChange(source *store.Session) durable.AgentChange {
	choice := inference.SessionModel(source.State, inference.SessionModelChoice{Model: e.runtimeCfg.DefaultModel, Provider: e.runtimeCfg.DefaultProvider})
	model, _ := inference.DurableModelRef(e.runtimeCfg.DefaultProvider, choice.Label())
	return durable.AgentChange{Model: model, Cwd: e.runtimeCfg.WorkspaceRoot, SystemPrompt: e.systemPrompt}
}

// CloneSession forks the journal at the same boundary as the Gi transcript.
// A missing journal boundary is an error; the fork must not silently lose context.
func (e *Engine) CloneSession(ctx context.Context, sourceID, target, title, agent, before string) (*store.Session, error) {
	if e == nil {
		return nil, errors.New("session engine unavailable")
	}
	if e.durable != nil {
		source, err := e.store.GetSession(ctx, sourceID)
		if err != nil {
			return nil, err
		}
		var at durable.ID
		if before != "" {
			messages, err := e.store.ListMessages(ctx, sourceID)
			if err != nil {
				return nil, err
			}
			found := false
			for _, msg := range messages {
				if msg.ID == before {
					found = true
					break
				}
				if msg.Role != "user" && msg.Role != "assistant" && msg.Role != "tool_result" {
					continue
				}
				key, _ := msg.Payload["durable_entry"].(string)
				if key == "" && msg.Role == "assistant" {
					key, _ = strings.CutPrefix(msg.ID, "durable-")
				}
				value, err := strconv.ParseUint(key, 10, 64)
				if err != nil || value == 0 || value > uint64(durable.MaxID) {
					return nil, errors.New("message has no durable fork boundary")
				}
				at = durable.ID(value)
			}
			if !found {
				return nil, errors.New("fork message not found")
			}
		}
		if err := e.durable.Fork(ctx, sourceID, target, at, before == "", e.durableSessionChange(source)); err != nil {
			return nil, err
		}
	}
	return e.store.CloneSessionBefore(ctx, sourceID, target, title, agent, before)
}

// ImportSessionContext seeds the durable journal from the same reduced
// provider context the runtime uses. This includes imported assistant tool calls,
// tool results, shell executions and an active compaction summary.
func (e *Engine) ImportSessionContext(ctx context.Context, session *store.Session) error {
	if e.durable == nil {
		return nil
	}
	snapshot, err := e.store.ContextSnapshot(ctx, session.ID)
	if err != nil {
		return err
	}
	projected := (&sessionRunner{store: e.store}).rawContextSnapshot(ctx, session.ID, snapshot)
	entries := make([]durable.EntryDraft, 0, len(projected))
	linked := make([]string, 0, len(projected))
	offset := 0
	if snapshot.Summary != "" {
		value, err := messageJSON(projected[0])
		if err != nil {
			return err
		}
		entries = append(entries, durable.EntryDraft{"kind": "gi.imported", "model": []any{value}})
		linked = append(linked, "")
		offset = 1
	}
	for i, stored := range snapshot.Messages {
		value, err := messageJSON(projected[offset+i])
		if err != nil {
			return err
		}
		entries = append(entries, durable.EntryDraft{"kind": "gi.imported", "model": []any{value}})
		linked = append(linked, stored.ID)
	}
	ids, err := e.durable.Import(ctx, session.ID, e.durableSessionChange(session), entries)
	if err != nil {
		return err
	}
	links := make(map[string]string, len(ids))
	for i, id := range ids {
		if linked[i] != "" {
			links[linked[i]] = durableEntryString(id)
		}
	}
	return e.store.LinkDurableViewEntries(ctx, session.ID, links)
}

func messageJSON(message goai.Message) (durable.JSON, error) {
	raw, err := json.Marshal(message)
	if err != nil {
		return nil, err
	}
	var value durable.JSON
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}
	return value, nil
}

func durableEntryString(id durable.ID) string { return strconv.FormatUint(uint64(id), 10) }
