package turnruntime

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"

	"github.com/rcarmo/go-ai/durable"
)

// Runtime binds application session keys to durable conversations. The binding
// lives in the same journal transaction that creates the conversation.
type Runtime struct {
	*durable.Harness
	bindings *durable.DocumentDefinition
	mu       sync.Mutex
}

var hostSessionDefinition = sync.OnceValues(func() (*durable.DocumentDefinition, error) {
	return durable.DefineDocument(durable.DefinitionOptions{
		Kind: "gi.host-session", Version: 1, Scope: "conversation",
		Initial:        func(seed durable.JSON) (durable.JSON, error) { return seed, nil },
		CheckpointWhen: func(durable.JSON, []durable.Operation, durable.CheckpointInfo) (bool, error) { return false, nil },
	})
})

// HostSession resolves the Gi session from a durable invocation without
// relying on an in-memory worker or exposing the application ID to the model.
func HostSession(ctx context.Context, api interface {
	ConversationID() durable.ID
	SnapshotDefinition(context.Context, *durable.DocumentDefinition, durable.ID, *string) (durable.ReadonlyValue, bool, error)
}) (string, error) {
	def, err := hostSessionDefinition()
	if err != nil {
		return "", err
	}
	value, found, err := api.SnapshotDefinition(ctx, def, api.ConversationID(), nil)
	if err != nil {
		return "", err
	}
	if !found {
		return "", errors.New("durable invocation has no Gi session binding")
	}
	id, found := value.Get("session")
	if !found || id.String() == "" {
		return "", errors.New("invalid Gi session binding")
	}
	return id.String(), nil
}

func OpenRuntime(ctx context.Context, path string, options durable.Options) (*Runtime, error) {
	bindings, err := durable.DefineDocument(durable.DefinitionOptions{
		Kind: "gi.session", Version: 1, Scope: "session", Family: true,
		Initial: func(seed durable.JSON) (durable.JSON, error) { return seed, nil },
		CheckpointWhen: func(durable.JSON, []durable.Operation, durable.CheckpointInfo) (bool, error) {
			return false, nil
		},
	})
	if err != nil {
		return nil, err
	}
	h, err := Open(ctx, path, options)
	if err != nil {
		return nil, err
	}
	return &Runtime{Harness: h, bindings: bindings}, nil
}

// Session returns the conversation already bound to key, or creates one with
// change if there is no binding. It never imports an old transcript.
func (r *Runtime) Session(ctx context.Context, key string, change durable.AgentChange) (*durable.ConversationHandle, error) {
	return r.session(ctx, key, change, nil)
}

// Import binds a new session and appends the requested provider context in
// the same durable transaction. An already bound session is left untouched.
func (r *Runtime) Import(ctx context.Context, key string, change durable.AgentChange, entries []durable.EntryDraft) ([]durable.ID, error) {
	var ids []durable.ID
	_, err := r.session(ctx, key, change, func(tx *durable.Tx, id durable.ID) error {
		ids = ids[:0]
		for _, draft := range entries {
			entry, err := tx.AppendEntry(id, draft)
			if err != nil {
				return err
			}
			ids = append(ids, entry.ID)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return ids, nil
}

func (r *Runtime) session(ctx context.Context, key string, change durable.AgentChange, init durable.ConversationInit) (*durable.ConversationHandle, error) {
	if strings.TrimSpace(key) == "" {
		return nil, errors.New("empty durable session key")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	c, err := r.lookup(ctx, key)
	if err != nil {
		return nil, err
	}
	if c != nil {
		if init != nil {
			return nil, errors.New("durable session already exists")
		}
		return c, nil
	}
	return r.CreateConversationWithInit(ctx, change, r.bind(key, init))
}

func (r *Runtime) lookup(ctx context.Context, key string) (*durable.ConversationHandle, error) {
	value, found, err := r.SnapshotDefinition(ctx, r.bindings, 0, &key)
	if err != nil || !found {
		return nil, err
	}
	value, found = value.Get("conversation")
	if !found {
		return nil, errors.New("missing conversation in durable session binding")
	}
	id, err := strconv.ParseUint(value.String(), 10, 64)
	if err != nil || id == 0 || id > uint64(durable.MaxID) {
		return nil, errors.New("invalid conversation in durable session binding")
	}
	return r.Conversation(ctx, durable.ID(id))
}

func (r *Runtime) bind(key string, init durable.ConversationInit) durable.ConversationInit {
	return func(tx *durable.Tx, id durable.ID) error {
		if _, err := tx.AcquireDocument(r.bindings, 0, &key, durable.JSON{"conversation": strconv.FormatUint(uint64(id), 10)}); err != nil {
			return err
		}
		def, err := hostSessionDefinition()
		if err != nil {
			return err
		}
		seed := durable.JSON{"session": key}
		host, err := tx.AcquireDocument(def, id, nil, seed)
		if err != nil {
			return err
		}
		// A fork may have created an initial document with no host key.
		if err := host.Set(seed); err != nil {
			return err
		}
		if init != nil {
			return init(tx, id)
		}
		return nil
	}
}

// Fork binds a new host session to a native child. With head=true, it forks
// from the last published entry; otherwise at=0 creates a clean child.
func (r *Runtime) Fork(ctx context.Context, source, target string, at durable.ID, head bool, change durable.AgentChange) error {
	if source == "" || target == "" || target == source {
		return errors.New("invalid durable fork session keys")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, err := r.lookup(ctx, target); err != nil || c != nil {
		if err != nil {
			return err
		}
		return errors.New("durable fork target already exists")
	}
	parent, err := r.lookup(ctx, source)
	if err != nil {
		return err
	}
	if parent != nil && head {
		if _, err := parent.Commit(ctx, func(tx *durable.Tx) (any, error) {
			var err error
			at, _, err = tx.LatestEntryID(parent.ID())
			return nil, err
		}); err != nil {
			return err
		}
	}
	if at == 0 {
		_, err := r.CreateConversationWithInit(ctx, change, r.bind(target, nil))
		return err
	}
	if parent == nil {
		return errors.New("durable fork source is missing")
	}
	_, err = parent.ForkWithInit(ctx, at, nil, r.bind(target, nil))
	return err
}
