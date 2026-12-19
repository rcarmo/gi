package turn

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rcarmo/gi/internal/config"
	gimcp "github.com/rcarmo/gi/internal/mcp"
	"github.com/rcarmo/gi/internal/mcp/mcptest"
	goai "github.com/rcarmo/go-ai"
	"github.com/rcarmo/go-ai/durable"
)

func TestDurableInitialAssistantPartialProjectsDraftAndThought(t *testing.T) {
	engine := &Engine{}
	events := engine.Subscribe("session")
	defer engine.Unsubscribe("session", events)
	runner := sessionRunner{engine: engine}
	run := &preparedTurnRun{sessionID: "session", turnID: "turn", agentID: "agent"}
	runner.durableEvent(t.Context(), run, map[durable.ID]observedDurableTool{}, durable.AgentEvent{
		Type: "message_start",
		Message: &durable.MessageReceipt{Role: goai.RoleAssistant, Content: []goai.ContentBlock{
			{Type: "thinking", Thinking: "initial thought"},
			{Type: "text", Text: "initial draft"},
		}},
	})

	first, second := <-events, <-events
	if first["type"] != "agent_thought_delta" || first["delta"] != "initial thought" || first["turn_id"] != "turn" {
		t.Fatalf("unexpected thought event: %#v", first)
	}
	if second["type"] != "agent_draft_delta" || second["delta"] != "initial draft" || second["chat_jid"] != "gi:session" {
		t.Fatalf("unexpected draft event: %#v", second)
	}

	runner.durableEvent(t.Context(), run, map[durable.ID]observedDurableTool{}, durable.AgentEvent{
		Type: "message_start",
		Message: &durable.MessageReceipt{Role: goai.RoleUser, Content: []goai.ContentBlock{{Type: "text", Text: "not a preview"}}},
	})
	select {
	case event := <-events:
		t.Fatalf("non-assistant start leaked a preview: %#v", event)
	default:
	}
}

func TestDurableEngineProjectsSubmittedPrompt(t *testing.T) {
	ctx := t.Context()
	s := openTestStore(t)
	workspace := t.TempDir()
	var requests, approvals, effects atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if requests.Add(1) == 1 {
			fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"tool_calls\":[{\"index\":0,\"id\":\"call-1\",\"type\":\"function\",\"function\":{\"name\":\"fixture_effect\",\"arguments\":\"{}\"}}]},\"finish_reason\":null}]}\n\ndata: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n")
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"Durable answer.\"},\"finish_reason\":null}]}\n\ndata: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":80,\"completion_tokens\":5,\"total_tokens\":85}}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	id := "gi-durable-fixture-" + filepath.Base(workspace)
	cfg := config.Load(workspace)
	cfg.DefaultModel = "openai/" + id
	path := filepath.Join(t.TempDir(), "turns.sqlite")
	registry := durable.NewRegistry()
	if err := registry.Register(durable.ToolRegistration{
		Definition:     goai.Tool{Name: "fixture_effect", Description: "Test approval", Parameters: json.RawMessage(`{"type":"object"}`)},
		Implementation: "gi.test.effect", Version: 1,
		Execute: func(context.Context, any, *durable.ToolAPI) (durable.ToolResult, error) {
			effects.Add(1)
			return durable.ToolResult{Content: "incorrectly executed"}, nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	options := durable.Options{Registry: registry,
		Models: func(provider goai.Provider, modelID string) *goai.Model {
			if provider != goai.ProviderOpenAI || modelID != id {
				return nil
			}
			return &goai.Model{ID: id, Provider: provider, Api: goai.ApiOpenAICompletions, BaseURL: srv.URL, ContextWindow: 8192, MaxTokens: 256}
		},
		RequestOptions: func(context.Context, durable.ModelRef) (*goai.StreamOptions, error) {
			return &goai.StreamOptions{APIKey: "local-test"}, nil
		},
	}
	open := func() *Engine {
		t.Helper()
		engine, err := openDurableEngine(ctx, s, cfg, path, options)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := engine.Close(); err != nil {
				t.Error(err)
			}
		})
		return engine
	}
	engine := open()
	if _, err := engine.RegisterHook(HookApproveTool, "test", func(_ context.Context, req HookRequest) (HookResponse, error) {
		if req.SessionID == "test-session" && req.ToolCall != nil && req.ToolCall.Name == "fixture_effect" {
			approvals.Add(1)
			return HookResponse{Block: true, Reason: "fixture denial"}, nil
		}
		return HookResponse{}, nil
	}); err != nil {
		t.Fatal(err)
	}
	session, err := s.CreateSession(ctx, "test-session", "Durable test", nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := engine.SubmitPrompt(ctx, RunInput{SessionID: session.ID, Prompt: "Run the durable fixture", Model: cfg.DefaultModel})
	if err != nil {
		t.Fatal(err)
	}
	waitForCondition(t, 5*time.Second, func() bool {
		t, err := s.GetTurn(ctx, result.TurnID)
		return err == nil && (t.Status == "completed" || t.Status == "failed")
	}, "durable turn settlement")
	messages, err := s.ListMessages(ctx, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 4 || messages[0].Role != "user" || messages[1].Payload["kind"] != "tool_calls" ||
		messages[2].Role != "tool_result" || !strings.Contains(messages[2].Content, "fixture denial") ||
		messages[3].Content != "Durable answer." || requests.Load() != 2 {
		t.Fatalf("expected a projected call, tool result and final answer, got messages=%+v requests=%d", messages, requests.Load())
	}
	measurement, err := s.LatestContextMeasurement(ctx, session.ID)
	if err != nil || measurement == nil || measurement.Tokens != 80 || measurement.TurnID != result.TurnID || measurement.Iteration != 2 {
		t.Fatalf("expected the last provider request's input occupancy: %+v, %v", measurement, err)
	}
	if approvals.Load() != 1 || effects.Load() != 0 {
		conv, lookupErr := engine.durable.Session(ctx, session.ID, durable.AgentChange{})
		if lookupErr == nil {
			if history, err := conv.Context(ctx); err == nil {
				for _, msg := range history.Messages {
					if msg.Role == goai.RoleToolResult {
						t.Logf("durable tool result: %+v", msg.Content)
					}
				}
			}
		}
		t.Fatalf("approval not enforced: approvals=%d effects=%d", approvals.Load(), effects.Load())
	}
	if err := engine.Close(); err != nil {
		t.Fatal(err)
	}
	// Pretend the application stopped after publishing the journal answer,
	// but before its view recorded terminal settlement.
	if _, err := s.DB().ExecContext(ctx, `update turns set status = 'running', phase = 'running' where id = ?`, result.TurnID); err != nil {
		t.Fatal(err)
	}
	engine = open()
	if err := engine.ResumeInterruptedWork(ctx); err != nil {
		t.Fatal(err)
	}
	waitForCondition(t, 5*time.Second, func() bool {
		turn, err := s.GetTurn(ctx, result.TurnID)
		return err == nil && (turn.Status == "completed" || turn.Status == "failed")
	}, "reopened durable turn")
	reopened, err := s.ListMessages(ctx, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(reopened) != len(messages) || requests.Load() != 2 {
		t.Fatalf("reattachment repeated work: messages=%+v requests=%d", reopened, requests.Load())
	}
	events, err := s.ListTurnEvents(ctx, result.TurnID)
	if err != nil {
		t.Fatal(err)
	}
	measurements := 0
	for _, event := range events {
		if event.Type == "context.measured" {
			measurements++
		}
	}
	if measurements != 1 {
		t.Fatalf("expected one context measurement after replay, got %d", measurements)
	}
	side, err := engine.RunSidePrompt(ctx, session.ID, "Side question", "", nil)
	if err != nil || side.Status != "success" || side.Result != "Durable answer." {
		t.Fatalf("durable side response: %+v %v", side, err)
	}
	parent, err := s.ListMessages(ctx, session.ID)
	if err != nil || len(parent) != len(reopened) || requests.Load() != 3 || effects.Load() != 0 {
		t.Fatalf("side prompt affected main view or tools: %v requests=%d effects=%d", err, requests.Load(), effects.Load())
	}
	for _, tc := range []struct {
		id, before  string
		wantHistory bool
	}{
		{"fork-at-head", "", true}, {"fork-before-first", reopened[0].ID, false},
	} {
		child, err := engine.CloneSession(ctx, session.ID, tc.id, "Fork fixture", "", tc.before)
		if err != nil {
			t.Fatal(err)
		}
		conversation, err := engine.durable.Session(ctx, child.ID, durable.AgentChange{})
		if err != nil {
			t.Fatal(err)
		}
		history, err := conversation.Context(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(history.Messages) != 0; got != tc.wantHistory {
			t.Fatalf("fork %s: want history=%v, got %+v", tc.id, tc.wantHistory, history.Messages)
		}
	}
	imported, err := s.CreateSession(ctx, "import-fixture", "Imported fixture", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddMessage(ctx, "imported-user", imported.ID, "user", "Imported prompt", nil); err != nil {
		t.Fatal(err)
	}
	if err := engine.ImportSessionContext(ctx, imported); err != nil {
		t.Fatal(err)
	}
	conversation, err := engine.durable.Session(ctx, imported.ID, durable.AgentChange{})
	if err != nil {
		t.Fatal(err)
	}
	history, err := conversation.Context(ctx)
	if err != nil || len(history.Messages) != 1 || history.Messages[0].Content[0].Text != "Imported prompt" {
		t.Fatalf("imported journal context: %+v %v", history, err)
	}
	if busy, err := engine.ResetSession(ctx, imported.ID, "Fresh context"); err != nil || busy {
		t.Fatalf("idle durable reset: busy=%v err=%v", busy, err)
	}
	history, err = conversation.Context(ctx)
	if err != nil || len(history.Messages) != 1 || history.Messages[0].Content[0].Text != "Fresh context" {
		t.Fatalf("reset did not change provider context: %+v %v", history, err)
	}

}

func TestDurableEngineForwardsSteeringDuringGeneration(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	s := openTestStore(t)
	workspace := t.TempDir()
	started, release, sawSteering := make(chan struct{}), make(chan struct{}), make(chan bool, 4)
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		raw, _ := io.ReadAll(req.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		if requests.Add(1) == 1 {
			close(started)
			select {
			case <-release:
			case <-req.Context().Done():
				return
			}
			fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"tool_calls\":[{\"index\":0,\"id\":\"round-1\",\"type\":\"function\",\"function\":{\"name\":\"fixture_noop\",\"arguments\":\"{}\"}}]},\"finish_reason\":null}]}\n\ndata: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n")
			return
		}
		select {
		case sawSteering <- bytes.Contains(raw, []byte("distinctive steering fixture")):
		default:
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"Updated answer.\"},\"finish_reason\":null}]}\n\ndata: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()
	cfg := config.Load(workspace)
	cfg.DefaultModel = "openai/steering-fixture"
	registry := durable.NewRegistry()
	if err := registry.Register(durable.ToolRegistration{
		Definition:     goai.Tool{Name: "fixture_noop", Description: "Return fixture text", Parameters: json.RawMessage(`{"type":"object"}`)},
		Implementation: "gi.test.noop", Version: 1, ReplaySafe: true,
		Execute: func(context.Context, any, *durable.ToolAPI) (durable.ToolResult, error) {
			return durable.ToolResult{Content: "fixture"}, nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	engine, err := openDurableEngine(ctx, s, cfg, filepath.Join(t.TempDir(), "turns.sqlite"), durable.Options{
		Registry: registry,
		Models: func(provider goai.Provider, id string) *goai.Model {
			return &goai.Model{ID: id, Provider: provider, Api: goai.ApiOpenAICompletions, BaseURL: srv.URL, MaxTokens: 256, ContextWindow: 8192}
		},
		RequestOptions: func(context.Context, durable.ModelRef) (*goai.StreamOptions, error) {
			return &goai.StreamOptions{APIKey: "local-test"}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := engine.Close(); err != nil {
			t.Error(err)
		}
	})
	session, err := s.CreateSession(ctx, "steering-session", "Steering test", nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := engine.SubmitPrompt(ctx, RunInput{SessionID: session.ID, Prompt: "First prompt", Model: cfg.DefaultModel})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("first provider request did not start")
	}
	if _, err := engine.SubmitPrompt(ctx, RunInput{SessionID: session.ID, Intent: "steer", Prompt: "distinctive steering fixture", Model: cfg.DefaultModel}); err != nil {
		t.Fatal(err)
	}
	waitForCondition(t, 3*time.Second, func() bool {
		messages, err := s.ListMessages(ctx, session.ID)
		return err == nil && len(messages) == 2 && messages[1].Content == "distinctive steering fixture"
	}, "native steering admission")
	unblock()
	select {
	case saw := <-sawSteering:
		if !saw {
			t.Fatal("next provider request missed the steering prompt")
		}
	case <-ctx.Done():
		t.Fatal("no provider request followed steering")
	}
	waitForCondition(t, 5*time.Second, func() bool {
		turn, err := s.GetTurn(ctx, result.TurnID)
		return err == nil && turn.Status == "completed"
	}, "steered durable turn settlement")
}

func TestDurableEngineAbortCancelsProvider(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	started, cancelled := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"Partial\"},\"finish_reason\":null}]}\n\n")
		w.(http.Flusher).Flush()
		close(started)
		select {
		case <-req.Context().Done():
			close(cancelled)
		case <-ctx.Done():
		}
	}))
	defer srv.Close()
	s := openTestStore(t)
	cfg := config.Load(t.TempDir())
	cfg.DefaultModel = "openai/abort-fixture"
	engine, err := openDurableEngine(ctx, s, cfg, filepath.Join(t.TempDir(), "turns.sqlite"), durable.Options{
		Models: func(provider goai.Provider, id string) *goai.Model {
			return &goai.Model{ID: id, Provider: provider, Api: goai.ApiOpenAICompletions, BaseURL: srv.URL, MaxTokens: 256, ContextWindow: 8192}
		},
		RequestOptions: func(context.Context, durable.ModelRef) (*goai.StreamOptions, error) {
			return &goai.StreamOptions{APIKey: "local-test"}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := engine.Close(); err != nil {
			t.Error(err)
		}
	}()
	session, err := s.CreateSession(ctx, "abort-session", "Abort test", nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := engine.SubmitPrompt(ctx, RunInput{SessionID: session.ID, Prompt: "Run until cancelled", Model: cfg.DefaultModel})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("provider did not start")
	}
	if err := engine.CancelActiveTurn(ctx, session.ID, result.TurnID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-cancelled:
	case <-ctx.Done():
		t.Fatal("durable abort did not close the provider request")
	}
	waitForCondition(t, 3*time.Second, func() bool {
		turn, err := s.GetTurn(ctx, result.TurnID)
		return err == nil && (turn.Status == "cancelled" || turn.Status == "aborted")
	}, "durable abort projection")
}

func TestDurableEngineRunsDiscoveredMCPTool(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	s := openTestStore(t)
	workspace := t.TempDir()
	fake := mcptest.New("Durable MCP fixture")
	t.Cleanup(fake.Close)
	mcpPath := filepath.Join(workspace, "mcp.json")
	if err := os.WriteFile(mcpPath, []byte(fmt.Sprintf(`{"mcpServers":{"fake":{"url":%q,"exposure":"direct"}}}`, fake.URL)), 0600); err != nil {
		t.Fatal(err)
	}
	catalogue := gimcp.LoadConfig(mcpPath, "", false)
	if len(catalogue.Errors) > 0 {
		t.Fatal(catalogue.Errors)
	}
	var requests atomic.Int32
	sawTool := make(chan bool, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		raw, _ := io.ReadAll(req.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		if requests.Add(1) == 1 {
			if !bytes.Contains(raw, []byte("mcp__fake__echo")) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"tool_calls\":[{\"index\":0,\"id\":\"mcp-1\",\"type\":\"function\",\"function\":{\"name\":\"mcp__fake__echo\",\"arguments\":\"{\\\"text\\\":\\\"durable\\\"}\"}}]},\"finish_reason\":null}]}\n\ndata: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n")
			return
		}
		select {
		case sawTool <- bytes.Contains(raw, []byte("echo:durable")):
		default:
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"MCP answer.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	cfg := config.Load(workspace)
	cfg.DefaultModel = "openai/mcp-fixture"
	engine, err := openDurableEngine(ctx, s, cfg, filepath.Join(t.TempDir(), "turns.sqlite"), durable.Options{
		Models: func(provider goai.Provider, id string) *goai.Model {
			return &goai.Model{ID: id, Provider: provider, Api: goai.ApiOpenAICompletions, BaseURL: srv.URL, MaxTokens: 256, ContextWindow: 8192}
		},
		RequestOptions: func(context.Context, durable.ModelRef) (*goai.StreamOptions, error) {
			return &goai.StreamOptions{APIKey: "local-test"}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := engine.Close(); err != nil {
			t.Error(err)
		}
	})
	engine.enableMCPWith(gimcp.NewManager(catalogue, workspace, ""))
	engine.awaitDirectMCPTools(ctx)
	row, err := s.CreateSession(ctx, "mcp-session", "MCP test", nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := engine.SubmitPrompt(ctx, RunInput{SessionID: row.ID, Prompt: "Echo durable", Model: cfg.DefaultModel})
	if err != nil {
		t.Fatal(err)
	}
	waitForCondition(t, 6*time.Second, func() bool {
		turn, err := s.GetTurn(ctx, result.TurnID)
		return err == nil && (turn.Status == "completed" || turn.Status == "failed")
	}, "MCP turn settlement")
	select {
	case ok := <-sawTool:
		if !ok {
			t.Fatal("provider did not receive the MCP tool result")
		}
	default:
		messages, _ := s.ListMessages(ctx, row.ID)
		t.Fatalf("no provider request followed the MCP tool: %+v", messages)
	}
	turn, err := s.GetTurn(ctx, result.TurnID)
	if err != nil || turn.Status != "completed" || requests.Load() != 2 {
		t.Fatalf("MCP durable turn did not complete: %+v %v, requests=%d", turn, err, requests.Load())
	}
}

func TestDurableSubturnScopeKeepsAnEmptyAllowlist(t *testing.T) {
	allowed, restricted := durableToolScope(map[string]any{"subturn_tools_restricted": true})
	if !restricted || allowed == nil || len(allowed) != 0 {
		t.Fatalf("empty subturn scope became unrestricted: %v %v", allowed, restricted)
	}
	allowed, restricted = durableToolScope(map[string]any{"subturn_tools_restricted": true, "effective_tools": []string{"shell", "read", "bash"}})
	if !restricted || strings.Join(allowed, ",") != "bash,read" {
		t.Fatalf("native tool scope did not map shell without expanding the allowlist: %v %v", allowed, restricted)
	}
}

func TestDurableShellExecutionPersistsContextWithoutATurn(t *testing.T) {
	ctx, store := t.Context(), openTestStore(t)
	cfg := config.Load(t.TempDir())
	engine, err := openDurableEngine(ctx, store, cfg, filepath.Join(t.TempDir(), "shell.sqlite"), durable.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := engine.Close(); err != nil {
			t.Error(err)
		}
	})
	session, err := store.CreateSession(ctx, "shell-session", "Shell session", nil)
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now().Add(-time.Second)
	result := ShellExecution{Command: "printf hello", Output: "hello", StartedAt: started, EndedAt: time.Now()}
	if err := engine.RecordShellExecution(ctx, session.ID, result); err != nil {
		t.Fatal(err)
	}
	conversation, err := engine.durable.Session(ctx, session.ID, durable.AgentChange{})
	if err != nil {
		t.Fatal(err)
	}
	history, err := conversation.Context(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(history.Messages) != 1 || history.Messages[0].Role != goai.RoleUser || len(history.Messages[0].Content) != 1 || !strings.Contains(history.Messages[0].Content[0].Text, "Ran `printf hello`") || !strings.Contains(history.Messages[0].Content[0].Text, "hello") {
		t.Fatalf("shell execution missing from durable model context: %+v", history.Messages)
	}
	result.Command, result.Output, result.Excluded = "printf hidden", "hidden", true
	result.StartedAt, result.EndedAt = time.Now().Add(-time.Second), time.Now()
	if err := engine.RecordShellExecution(ctx, session.ID, result); err != nil {
		t.Fatal(err)
	}
	history, err = conversation.Context(ctx)
	if err != nil {
		t.Fatal(err)
	}
	messages, err := store.ListMessages(ctx, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	// The view can assign the same millisecond to two writes and break ties
	// by ID. Identify the two commands rather than assuming insertion order.
	type shellRow struct {
		output   string
		excluded any
	}
	rows := map[string]shellRow{}
	for _, message := range messages {
		command, _ := message.Payload["command"].(string)
		rows[command] = shellRow{message.Content, message.Payload["exclude_from_context"]}
	}
	if len(history.Messages) != 1 || len(messages) != 2 ||
		rows["printf hello"] != (shellRow{"hello", false}) || rows["printf hidden"] != (shellRow{"hidden", true}) {
		t.Fatalf("!! changed context or was not retained in view: history=%+v messages=%+v", history.Messages, messages)
	}
}

func TestDurableImportPreservesToolTurnsAndForkLinks(t *testing.T) {
	ctx, store := t.Context(), openTestStore(t)
	cfg := config.Load(t.TempDir())
	engine, err := openDurableEngine(ctx, store, cfg, filepath.Join(t.TempDir(), "import-tools.sqlite"), durable.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	session, err := store.CreateSession(ctx, "import-tools", "Imported tools", nil)
	if err != nil {
		t.Fatal(err)
	}
	messages := []struct {
		id, role, content string
		payload           map[string]any
	}{
		{"u", "user", "Use the shell", map[string]any{"kind": "chat"}},
		{"a", "assistant", "[tool_call: shell]", map[string]any{"kind": "tool_calls", "display_text": "", "tool_calls": []any{map[string]any{"id": "call-1", "name": "shell", "arguments": map[string]any{"command": "pwd"}}}}},
		{"t", "tool_result", "/work", map[string]any{"kind": "tool_result", "tool_call_id": "call-1", "tool_name": "shell"}},
	}
	for _, m := range messages {
		if err := store.AddMessage(ctx, m.id, session.ID, m.role, m.content, m.payload); err != nil {
			t.Fatal(err)
		}
	}
	if err := engine.ImportSessionContext(ctx, session); err != nil {
		t.Fatal(err)
	}
	conversation, err := engine.durable.Session(ctx, session.ID, durable.AgentChange{})
	if err != nil {
		t.Fatal(err)
	}
	history, err := conversation.Context(ctx)
	if err != nil || len(history.Messages) != 3 {
		t.Fatalf("imported context len=%d err=%v: %+v", len(history.Messages), err, history.Messages)
	}
	if history.Messages[1].Role != goai.RoleAssistant || len(history.Messages[1].Content) != 2 || history.Messages[1].Content[1].Name != "shell" || history.Messages[2].Role != goai.RoleToolResult || history.Messages[2].ToolCallID != "call-1" {
		t.Fatalf("imported tool exchange changed: %+v", history.Messages)
	}
	stored, err := store.ListMessages(ctx, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range stored {
		if m.Payload["durable_entry"] == "" {
			t.Fatalf("message %s has no durable fork boundary", m.ID)
		}
	}
}
