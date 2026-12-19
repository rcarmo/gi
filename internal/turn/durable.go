package turn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rcarmo/gi/internal/compaction"
	"github.com/rcarmo/gi/internal/config"
	"github.com/rcarmo/gi/internal/inference"
	"github.com/rcarmo/gi/internal/shellenv"
	"github.com/rcarmo/gi/internal/store"
	"github.com/rcarmo/gi/internal/tools"
	"github.com/rcarmo/gi/internal/turnruntime"
	goai "github.com/rcarmo/go-ai"
	"github.com/rcarmo/go-ai/durable"
	durabletools "github.com/rcarmo/go-ai/durable/tools"
)

// StatePaths keeps the application view and the authoritative turn journal
// out of Gi's old database. No contents are copied from the old database.
func StatePaths(base string) (projection, journal string) {
	return base + ".durable-view.sqlite", base + ".durable-turns.sqlite"
}

// OpenDurableEngine is the production constructor. It fails if the journal
// cannot be opened, rather than routing a model turn through another engine.
func OpenDurableEngine(ctx context.Context, s *store.Store, cfg config.RuntimeConfig, journal string) (*Engine, error) {
	return OpenDurableEngineWithOptions(ctx, s, cfg, journal, durable.Options{Models: inference.DurableModel, RequestOptions: inference.DurableRequestOptions})
}

// OpenDurableEngineWithOptions is the durable constructor for callers that
// provide their own local model catalogue and request credentials. It uses the
// same production journal, extensions, tools and host adapters.
func OpenDurableEngineWithOptions(ctx context.Context, s *store.Store, cfg config.RuntimeConfig, journal string, providerOptions durable.Options) (*Engine, error) {
	registry := durable.NewRegistry()
	fs := durabletools.LocalEnv(cfg.WorkspaceRoot)
	for _, tool := range []durable.ToolRegistration{
		durabletools.Read(fs), durabletools.Edit(fs), durabletools.Write(fs), durabletools.Bash(fs, durabletools.BashOptions{
			Prepare: func(ctx context.Context, command *durabletools.BashExecution, _ *durable.ToolAPI) error {
				prepared, err := shellenv.Prepare(ctx, s.DB(), cfg.ShellPath, command.Command)
				if err != nil {
					return err
				}
				command.Command = prepared.Command
				if prepared.Env != nil {
					command.InheritEnv = false
					command.Env = make(map[string]string, len(prepared.Env))
					for _, value := range prepared.Env {
						key, value, ok := strings.Cut(value, "=")
						if ok {
							command.Env[key] = value
						}
					}
				}
				return nil
			},
		}),
	} {
		if err := registry.Register(tool); err != nil {
			return nil, fmt.Errorf("register durable tool %s: %w", tool.Definition.Name, err)
		}
	}
	sandbox, err := durable.NewQuickJSSandbox(ctx)
	if err != nil {
		return nil, fmt.Errorf("open durable codemode sandbox: %w", err)
	}
	codemode, err := durable.NewCodemodeExtension(sandbox)
	if err == nil {
		err = registry.Install(&codemode)
	}
	if err != nil {
		return nil, errors.Join(err, sandbox.Close(context.WithoutCancel(ctx)))
	}
	providerOptions.Registry = registry
	engine, err := openDurableEngine(ctx, s, cfg, journal, providerOptions)
	if err != nil {
		return nil, errors.Join(err, sandbox.Close(context.WithoutCancel(ctx)))
	}
	engine.durableCodemode = sandbox
	return engine, nil
}

func openDurableEngine(ctx context.Context, s *store.Store, cfg config.RuntimeConfig, journal string, options durable.Options) (*Engine, error) {
	e := newProjectionEngine(s, cfg, cfg.SystemPrompt)
	if options.Registry == nil {
		options.Registry = durable.NewRegistry()
	}
	if err := options.Registry.Install(&durable.Extension{Name: "gi.hooks", ToolHooks: durable.ToolHooks{BeforeTool: e.beforeDurableTool}, CompactionHooks: durable.CompactionHooks{BeforeCompact: e.beforeDurableCompact}}); err != nil {
		return nil, errors.Join(err, e.Close())
	}
	e.durableRegistry = options.Registry
	for _, name := range []string{"skills", "messages", "plan"} {
		tool, found := e.tools.GetRegistered(name)
		if !found {
			return nil, errors.Join(fmt.Errorf("Gi tool %q is missing", name), e.Close())
		}
		if err := e.registerDurableHostTool(tool); err != nil {
			return nil, errors.Join(fmt.Errorf("register durable host tool %s: %w", name, err), e.Close())
		}
	}

	if options.Env == nil {
		options.Env = func(ctx context.Context, target durable.EnvTarget) (durable.ExecutionEnvironment, error) {
			sessionID, err := turnruntime.HostSession(ctx, target.Read)
			if err != nil {
				return nil, err
			}
			return &durableToolEnvironment{Env: durabletools.LocalEnv(target.Cwd), sessionID: sessionID, taskID: target.Read.TaskID()}, nil
		}
	}
	runtime, err := turnruntime.OpenRuntime(ctx, journal, options)
	if err != nil {
		return nil, errors.Join(err, e.Close())
	}
	e.durable = runtime
	return e, nil
}

// runDurableTurn submits an application request exactly once. The durable
// journal owns generation and tool execution; Gi's SQLite rows are a view.
func (r *sessionRunner) runDurableTurn(ctx context.Context, s *store.Store, run *preparedTurnRun) {
	finish := func(err error) {
		if r.engine.closing.Load() {
			return // Leave the journal to settle and reattach on the next launch.
		}
		if errors.Is(err, context.Canceled) {
			r.finishTurn(s, run.turnID, run.sessionID, run.agentID, run.model, "aborted", "", "cancelled")
			return
		}
		r.finishTurn(s, run.turnID, run.sessionID, run.agentID, run.model, "failed", "Durable turn: "+err.Error(), "durable_turn")
	}
	model, err := inference.DurableModelRef(r.engine.runtimeCfg.DefaultProvider, run.model)
	if err != nil {
		finish(err)
		return
	}
	level, _ := run.turn.Metadata["selected_thinking_level"].(string)
	thinking := goai.ModelThinkingLevel(level)
	change := durable.AgentChange{Model: model, Cwd: r.engine.runtimeCfg.WorkspaceRoot, SystemPrompt: r.engine.systemPrompt, ThinkingLevel: thinking}
	conversation, err := r.engine.durable.Session(ctx, run.sessionID, change)
	if err != nil {
		finish(err)
		return
	}
	if run.turn.Metadata["durable_resume_cancel"] == true {
		if err := conversation.Abort(ctx); err != nil {
			finish(err)
		} else {
			finish(context.Canceled)
		}
		return
	}
	cfg := r.engine.runtimeCfg
	transport := goai.Transport(cfg.Transport)
	switch transport {
	case goai.TransportAuto, goai.TransportSSE, goai.TransportWebSocket, goai.TransportWebSocketCached:
	default:
		transport = ""
	}
	autoCompact := r.engine.autoCompaction()
	settings := durable.RequestSettings{Transport: transport}
	compactionPolicy := durable.CompactionSettings{Enabled: &autoCompact}
	if cfg.Compaction.ReserveTokens > 0 {
		compactionPolicy.ReserveTokens = &cfg.Compaction.ReserveTokens
	}
	// Native foreground compaction checks contextWindow - reserve. Preserve
	// Gi's absolute threshold when it is below the model's available budget.
	if catalogue := inference.DurableModel(model.Provider, model.ID); catalogue != nil && cfg.Compaction.ThresholdTokens > 0 {
		reserve := catalogue.ContextWindow - cfg.Compaction.ThresholdTokens
		if reserve > cfg.Compaction.ReserveTokens {
			compactionPolicy.ReserveTokens = &reserve
			zero := 0
			compactionPolicy.BackgroundTokens = &zero
		}
	}
	if cfg.Compaction.KeepRecentTokens > 0 {
		compactionPolicy.KeepRecentTokens = &cfg.Compaction.KeepRecentTokens
	}
	if run.turn.Metadata["operation"] == "manual_compaction" {
		zero := 0
		compactionPolicy.KeepRecentTokens = &zero
	}
	patch := durable.AgentPatch{Model: &model, ThinkingLevel: &thinking, Settings: &settings, Compaction: &compactionPolicy}
	codemodeOff := r.engine.sessionCodemodeMode(ctx, run.sessionID) == "off"
	if allowed, restricted := durableToolScope(run.turn.Metadata); restricted {
		if codemodeOff {
			allowed = slices.DeleteFunc(allowed, func(name string) bool { return name == codemodeToolName })
		}
		patch.Tools = &allowed
	} else {
		removed := []string{}
		if codemodeOff {
			removed = append(removed, codemodeToolName)
		}
		patch.ToolsRemoved = &removed // Default registry minus explicit removals.
	}
	if cfg.MaxIterations > 0 {
		patch.MaxTurns = &cfg.MaxIterations
	}
	if err := conversation.ConfigurePatch(ctx, patch); err != nil {
		finish(err)
		return
	}
	if run.turn.Metadata["operation"] == "manual_compaction" {
		sequence, compactErr := s.BeginCompaction(ctx, run.sessionID, run.turnID, map[string]any{"operation": "manual_compaction", "agent_id": run.agentID, "model": run.model})
		if compactErr != nil {
			finish(compactErr)
			return
		}
		var instructions *string
		if text, _ := run.turn.Metadata["custom_instructions"].(string); text != "" {
			instructions = &text
		}
		var summary string
		id, compactErr := conversation.Compact(ctx, instructions)
		if compactErr == nil {
			var task durable.TaskRecord
			task, compactErr = r.engine.durable.WaitForTask(ctx, id)
			if compactErr == nil && task.State.Outcome != nil {
				if task.State.Outcome.Status != "completed" {
					compactErr = fmt.Errorf("compaction ended with outcome %s", task.State.Outcome.Status)
				} else {
					summary, compactErr = r.projectedCompactionSummary(ctx, conversation.ID(), task.State.Outcome.Result)
				}
			} else if compactErr == nil && task.State.Status != "done" {
				compactErr = fmt.Errorf("compaction ended with status %s", task.State.Status)
			}
		}
		if id != 0 && ctx.Err() != nil {
			if r.engine.closing.Load() {
				return // Leave the native operation to settle or reattach.
			}
			abortCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			abortErr := conversation.Abort(abortCtx)
			cancel()
			compactErr = errors.Join(context.Canceled, abortErr)
		}
		outcome := "completed"
		if compactErr != nil {
			outcome = "failed"
			if ctx.Err() != nil || isCancellationError(compactErr) {
				outcome = "cancelled"
			}
		}
		committed, finishErr := s.FinishProjectedCompaction(context.WithoutCancel(ctx), run.sessionID, run.turnID, sequence, outcome, summary, map[string]any{"operation": "manual_compaction", "durable": true})
		if compactErr == nil {
			compactErr = finishErr
			if committed == "cancelled" && compactErr == nil {
				compactErr = context.Canceled
			}
		}
		if compactErr != nil {
			finish(compactErr)
		} else {
			_, _ = r.engine.emitHook(context.WithoutCancel(ctx), HookRequest{Name: HookSessionCompact, SessionID: run.sessionID, TurnID: run.turnID, AgentID: run.agentID, Model: run.model, Payload: map[string]any{"operation": "manual_compaction"}})
			r.finishTurnOK(s, run.turnID, run.sessionID, run.agentID, run.model, 0)
		}
		return
	}
	stream, err := r.engine.durable.WatchEvents(ctx, conversation.ID())
	if err != nil {
		finish(err)
		return
	}
	defer stream.Stop()
	var toolMu sync.Mutex
	activeTools := map[durable.ID]observedDurableTool{}
	if err := stream.Start(func(_ context.Context, events []durable.AgentEvent) error {
		toolMu.Lock()
		defer toolMu.Unlock()
		for _, event := range events {
			if event.Type == "compaction_end" {
				r.finishAutomaticCompactionView(ctx, run, conversation.ID(), event.Task, ctx.Err() != nil)
			}
			r.durableEvent(ctx, run, activeTools, event)
		}
		return nil
	}); err != nil {
		finish(err)
		return
	}
	user := r.userMessageWithProviderSafeMedia(ctx, run.sessionID, run.prompt, run.turn.Metadata)
	input := durable.Input{RequestID: run.turnID, Blocks: user.Content}
	submission, err := conversation.Submit(ctx, input)
	if err != nil {
		finish(err)
		return
	}
	result, err := r.waitDurableTurn(ctx, run, conversation, submission)
	if err != nil {
		if ctx.Err() != nil && !r.engine.closing.Load() {
			abortCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			abortErr := conversation.Abort(abortCtx)
			cancel()
			if abortErr != nil {
				finish(abortErr)
				return
			}
		}
		if ctx.Err() != nil && !r.engine.closing.Load() {
			stream.Stop()
			r.finishAutomaticCompactionView(ctx, run, conversation.ID(), 0, true)
			toolMu.Lock()
			for task, tool := range activeTools {
				r.projectDurableToolEvent(ctx, run, task, tool.name, tool.callID, "cancelled", map[string]any{"duration_ms": time.Since(tool.started).Milliseconds()})
				delete(activeTools, task)
			}
			toolMu.Unlock()
		}
		finish(err)
		return
	}
	if result.Submission.Status != "done" || result.Message == nil {
		finish(fmt.Errorf("submission %d did not produce an answer (%s)", submission.ID(), result.Record.Reason))
		return
	}
	// Reconcile the current projection if turn settlement reached this
	// goroutine before the terminal compaction event reached the watcher.
	r.finishAutomaticCompactionView(ctx, run, conversation.ID(), 0, false)
	previousResponses, err := r.projectDurableActivity(ctx, run, conversation, result.Record)
	if err != nil {
		finish(err)
		return
	}
	if result.Record.Entry != 0 {
		if err := s.LinkDurableUserEntry(ctx, run.sessionID, run.turnID, durableEntryString(result.Record.Entry)); err != nil {
			finish(err)
			return
		}
	}
	var text strings.Builder
	for _, block := range result.Message.Content {
		if block.Type == "text" {
			text.WriteString(block.Text)
		}
	}
	msgID := fmt.Sprintf("durable-reply-%020d", result.Record.Answer)
	payload := map[string]any{"kind": "chat", "turn_id": run.turnID, "agent_id": run.agentID, "durable_submission": submission.ID(), "durable_entry": durableEntryString(result.Record.Answer), "provider_content_blocks": result.Message.Content}
	iterations := previousResponses + 1
	measurement := responseContextMeasurement(run.model, result.Message.Usage, iterations)
	inserted, err := s.AddDurableViewReply(ctx, msgID, run.sessionID, run.turnID, text.String(), payload, measurement)
	if err != nil {
		finish(err)
		return
	}
	if inserted {
		if measurement != nil {
			r.engine.PublishRuntimeTurnEvent("context_measured", run.sessionID, run.turnID, "", "running", "inference", measurement)
		}
		r.broadcastPost(run.sessionID, run.turnID, msgID, text.String(), run.agentID)
	}
	r.finishTurnOK(s, run.turnID, run.sessionID, run.agentID, run.model, iterations)
}

// Read the exact write owned by the compaction task; do not infer a summary
// from the latest visible transcript or repeat the provider request.
func (r *sessionRunner) projectedCompactionSummary(ctx context.Context, conversation durable.ID, result *durable.TaskValue) (string, error) {
	if result == nil {
		return "", errors.New("compaction result unavailable")
	}
	raw, err := json.Marshal(result.Value)
	if err != nil {
		return "", err
	}
	var ids struct {
		Entry      durable.ID `json:"entryId"`
		Submission durable.ID `json:"submissionId"`
	}
	if err := json.Unmarshal(raw, &ids); err != nil {
		return "", err
	}
	if ids.Submission != 0 {
		submission, err := r.engine.durable.Submission(ctx, ids.Submission)
		if err != nil {
			return "", err
		}
		settled, err := submission.Wait(ctx)
		if err != nil {
			return "", err
		}
		if settled.Record.Status != "done" || settled.Record.Conversation != conversation {
			return "", fmt.Errorf("compaction write not applied: %s", settled.Record.Status)
		}
		ids.Entry = settled.Record.Entry
	}
	if ids.Entry == 0 {
		return "", errors.New("compaction entry unavailable")
	}
	entry, found, err := r.engine.durable.Entry(ctx, ids.Entry)
	if err != nil {
		return "", err
	}
	if !found || entry.Conversation != conversation || entry.Kind != "pi.compaction" || len(entry.Model) != 1 {
		return "", errors.New("invalid durable compaction entry")
	}
	message := entry.Model[0]
	text := goai.GetTextContent(&goai.Message{Role: message.Role, Content: message.Content})
	summary, hasPrefix := strings.CutPrefix(text, compaction.SummaryPrefix)
	summary, hasSuffix := strings.CutSuffix(summary, compaction.SummarySuffix)
	if !hasPrefix || !hasSuffix || strings.TrimSpace(summary) == "" {
		return "", errors.New("invalid durable compaction summary")
	}
	return summary, nil
}

type observedDurableTool struct {
	name, callID string
	started      time.Time
}

func (r *sessionRunner) projectDurableToolEvent(ctx context.Context, run *preparedTurnRun, task durable.ID, name, callID, phase string, payload map[string]any) {
	if task == 0 || callID == "" {
		return
	}
	payload["tool"], payload["tool_call_id"], payload["occurrence_id"] = name, callID, durableEntryString(task)
	if err := r.store.AppendTurnEffectEvent(context.WithoutCancel(ctx), run.turnID, run.sessionID, "tool."+phase, payload); err != nil {
		return // A replaced claim cannot project old watcher events.
	}
	r.engine.broadcast(run.sessionID, map[string]any{"type": "tool_activity_changed", "chat_jid": "gi:" + run.sessionID, "turn_id": run.turnID})
}

func (r *sessionRunner) durableEvent(ctx context.Context, run *preparedTurnRun, activeTools map[durable.ID]observedDurableTool, event durable.AgentEvent) {
	emit := func(kind string, values map[string]any) {
		values["type"], values["chat_jid"], values["turn_id"] = kind, "gi:"+run.sessionID, run.turnID
		r.engine.broadcast(run.sessionID, values)
	}
	switch event.Type {
	case "message_start":
		if event.Message == nil || event.Message.Role != goai.RoleAssistant {
			return
		}
		for _, block := range event.Message.Content {
			switch block.Type {
			case "text":
				if block.Text != "" {
					emit("agent_draft_delta", map[string]any{"delta": block.Text})
				}
			case "thinking":
				if block.Thinking != "" {
					emit("agent_thought_delta", map[string]any{"delta": block.Thinking})
				}
			}
		}
	case "message_update":
		for _, change := range event.Changes {
			switch change.Type {
			case "text_delta":
				emit("agent_draft_delta", map[string]any{"delta": change.Delta})
			case "thinking_delta":
				emit("agent_thought_delta", map[string]any{"delta": change.Delta})
			}
		}
	case "tool_execution_start":
		activeTools[event.Task] = observedDurableTool{event.ToolName, event.ToolCallID, time.Now()}
		r.projectDurableToolEvent(ctx, run, event.Task, event.ToolName, event.ToolCallID, "started", map[string]any{"preview": store.ToolActivityPreview(event.Args)})
		emit("tool_call_start", map[string]any{"id": event.ToolCallID, "name": event.ToolName})
		r.engine.PublishRuntimeToolEvent("tool_started", run.sessionID, run.turnID, run.agentID, event.ToolName, event.ToolCallID, 0, nil,
			map[string]any{"occurrence_id": durableEntryString(event.Task), "arguments": event.Args})
	case "tool_execution_update":
		if event.OutputChange != nil {
			if preview := store.ToolOutputPreview(event.Output); preview != nil {
				r.projectDurableToolEvent(ctx, run, event.Task, event.ToolName, event.ToolCallID, "output", preview)
			}
		}
	case "tool_execution_end":
		emit("tool_call_end", map[string]any{"id": event.ToolCallID, "name": event.ToolName})
		kind := "tool_finished"
		var err error
		payload := map[string]any{"occurrence_id": durableEntryString(event.Task), "output": event.Output}
		if event.Message != nil {
			_, text, _ := durableActivityMessage(*event.Message)
			payload["output"], payload["details"] = text, event.Message.Details
			if event.Message.IsError {
				kind, err = "tool_failed", errors.New(text)
			}
		} else if event.Error != "" {
			kind, err = "tool_failed", errors.New(event.Error)
		}
		terminal := map[string]any{}
		if tool, ok := activeTools[event.Task]; ok {
			terminal["duration_ms"] = time.Since(tool.started).Milliseconds()
			delete(activeTools, event.Task)
		}
		if ctx.Err() != nil {
			kind = "tool_cancelled"
		}
		r.projectDurableToolEvent(ctx, run, event.Task, event.ToolName, event.ToolCallID, strings.TrimPrefix(kind, "tool_"), terminal)
		r.engine.PublishRuntimeToolEvent(kind, run.sessionID, run.turnID, run.agentID, event.ToolName, event.ToolCallID, 0, err, payload)
	}
}

func (e *Engine) resumeDurableView(ctx context.Context) error {
	e.durableViewOnce.Do(func() {
		e.awaitDirectMCPTools(ctx)
		sessions, err := e.store.ReopenDurableView(ctx)
		if err != nil {
			e.durableViewErr = err
			return
		}
		for _, sessionID := range sessions {
			e.durableViewErr = errors.Join(e.durableViewErr, e.startNextQueuedTurn(ctx, sessionID))
		}
		if e.durableViewErr == nil {
			e.durableViewErr = e.durable.Resume(ctx)
		}
	})
	return e.durableViewErr
}

func (e *Engine) runDurableSidePrompt(ctx context.Context, sessionID, prompt, system, model string, emit func(string, string)) (*SidePromptResult, error) {
	ref, err := inference.DurableModelRef(e.runtimeCfg.DefaultProvider, model)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(system) == "" {
		system = SidePromptDefaultSystem
	}
	tools := []string{}
	change := durable.AgentChange{Model: ref, SystemPrompt: system, Tools: &tools, Extensions: &tools}
	parent, err := e.durable.Session(ctx, sessionID, durable.AgentChange{Model: ref, Cwd: e.runtimeCfg.WorkspaceRoot, SystemPrompt: e.systemPrompt})
	if err != nil {
		return nil, fmt.Errorf("side parent session: %w", err)
	}
	one := 1
	view, err := parent.View(ctx, durable.ConversationWindow{Min: &one, Max: &one})
	if err != nil {
		return nil, fmt.Errorf("side parent view: %w", err)
	}
	copy, err := view.Copy(durable.DefaultLimits())
	if err != nil {
		return nil, err
	}
	var side *durable.ConversationHandle
	if len(copy.Entries) == 0 {
		side, err = e.durable.CreateConversation(ctx, change)
	} else {
		side, err = parent.ForkWithInit(ctx, copy.Entries[len(copy.Entries)-1].ID, &change, nil)
	}
	if err != nil {
		return nil, fmt.Errorf("side conversation: %w", err)
	}
	var emitted atomic.Bool
	journalCtx := context.WithoutCancel(ctx)
	if emit != nil {
		stream, err := e.durable.WatchEvents(journalCtx, side.ID())
		if err != nil {
			return nil, fmt.Errorf("side event stream: %w", err)
		}
		defer stream.Stop()
		if err := stream.Start(func(_ context.Context, events []durable.AgentEvent) error {
			for _, event := range events {
				for _, part := range event.Changes {
					if part.Type == "text_delta" || part.Type == "thinking_delta" {
						emitted.Store(true)
						emit(part.Type, part.Delta)
					}
				}
			}
			return nil
		}); err != nil {
			return nil, fmt.Errorf("side event start: %w", err)
		}
	}
	if emit != nil {
		// Publish a start-level stream event before the request can block. This
		// keeps streaming clients cancellable even when a provider's first
		// partial commit is delayed until after its transport flushes.
		emit("text_delta", "")
	}
	submission, err := side.Submit(journalCtx, durable.Input{Content: prompt})
	if err != nil {
		return nil, err
	}
	type sideWait struct {
		result durable.Settlement
		err    error
	}
	waited := make(chan sideWait, 1)
	go func() {
		result, err := submission.Wait(journalCtx)
		waited <- sideWait{result: result, err: err}
	}()
	var settled sideWait
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case settled = <-waited:
	}
	if settled.err != nil {
		return nil, settled.err
	}
	result := settled.result
	if result.Submission.Status != "done" || result.Message == nil {
		return nil, fmt.Errorf("durable side prompt: %s", result.Record.Reason)
	}
	var text, thinking strings.Builder
	for _, part := range result.Message.Content {
		switch part.Type {
		case "text":
			text.WriteString(part.Text)
		case "thinking":
			thinking.WriteString(part.Thinking)
		}
		if text.Len()+thinking.Len() > 512*1024 {
			return nil, errors.New("side prompt output exceeds limit")
		}
	}
	if emit != nil && !emitted.Load() && text.Len() > 0 {
		emit("text_delta", text.String())
	}
	return &SidePromptResult{Status: "success", Result: text.String(), Thinking: thinking.String(), Model: model}, nil
}

func durableToolScope(metadata map[string]any) ([]string, bool) {
	if metadata["subturn_tools_restricted"] != true {
		return nil, false
	}
	names := tools.EffectiveToolNamesFromMetadata(metadata)
	allowed := make([]string, 0, len(names))
	for _, name := range names {
		if name == "shell" {
			name = "bash"
		}
		allowed = append(allowed, name)
	}
	return tools.NormalizeToolNames(allowed), true
}
