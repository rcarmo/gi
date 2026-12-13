package turnruntime

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	goai "github.com/rcarmo/go-ai"
	"github.com/rcarmo/go-ai/durable"
	_ "github.com/rcarmo/go-ai/inference/provider/openai"
)

func TestJournalReopensWithoutRepeatingGenerationOrTool(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	var generations, toolRuns atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if generations.Add(1) == 1 {
			fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"tool_calls\":[{\"index\":0,\"id\":\"call-1\",\"type\":\"function\",\"function\":{\"name\":\"lookup\",\"arguments\":\"{}\"}}]},\"finish_reason\":null}]}\n\ndata: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\n")
		} else {
			fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"Test answer.\"},\"finish_reason\":null}]}\n\ndata: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	model := &goai.Model{ID: "test-model", Provider: goai.ProviderOpenAI, Api: goai.ApiOpenAICompletions, BaseURL: srv.URL, ContextWindow: 8192, MaxTokens: 256}
	registry := durable.NewRegistry()
	if err := registry.Register(durable.ToolRegistration{
		Definition:     goai.Tool{Name: "lookup", Description: "Return the test value", Parameters: json.RawMessage(`{"type":"object"}`)},
		Implementation: "gi.test.lookup", Version: 1, ReplaySafe: false,
		Execute: func(context.Context, any, *durable.ToolAPI) (durable.ToolResult, error) {
			toolRuns.Add(1)
			return durable.ToolResult{Content: "test value"}, nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	options := durable.Options{
		Registry: registry,
		Models: func(provider goai.Provider, id string) *goai.Model {
			if provider == model.Provider && id == model.ID {
				return model
			}
			return nil
		},
		RequestOptions: func(context.Context, durable.ModelRef) (*goai.StreamOptions, error) {
			return &goai.StreamOptions{APIKey: "local-test"}, nil
		},
	}
	path := filepath.Join(t.TempDir(), "turns.durable.sqlite")
	open := func() *Runtime {
		h, err := OpenRuntime(ctx, path, options)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := h.Close(closeCtx); err != nil {
				t.Error(err)
			}
		})
		return h
	}
	h := open()
	root, err := h.Session(ctx, "test-session", durable.AgentChange{Model: durable.ModelRef{Provider: model.Provider, ID: model.ID}})
	if err != nil {
		t.Fatal(err)
	}
	input := durable.Input{Content: "Look up the test value", RequestID: "client-request-1"}
	submit := func(c *durable.ConversationHandle) durable.ID {
		handle, err := c.Submit(ctx, input)
		if err != nil {
			t.Fatal(err)
		}
		settled, err := handle.Wait(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if settled.Submission.Status != "done" || settled.Message == nil || len(settled.Message.Content) != 1 || settled.Message.Content[0].Text != "Test answer." {
			t.Fatalf("unexpected settlement: %+v", settled)
		}
		return handle.ID()
	}
	id := submit(root)
	if err := h.Close(ctx); err != nil {
		t.Fatal(err)
	}
	h = open()
	reopened, err := h.Session(ctx, "test-session", durable.AgentChange{})
	if err != nil {
		t.Fatal(err)
	}
	if reopened.ID() != root.ID() {
		t.Fatalf("session binding changed: got %d, want %d", reopened.ID(), root.ID())
	}
	if got := submit(reopened); got != id {
		t.Fatalf("submission ID changed: got %d, want %d", got, id)
	}
	if got := generations.Load(); got != 2 {
		t.Errorf("provider requests: got %d, want 2", got)
	}
	if got := toolRuns.Load(); got != 1 {
		t.Errorf("tool executions: got %d, want 1", got)
	}
}
