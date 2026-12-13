package turn

import (
	"context"
	"log"

	"github.com/rcarmo/gi/internal/config"
	"github.com/rcarmo/gi/internal/inference"
	"github.com/rcarmo/gi/internal/store"
)

// legacyFixtureRuntime keeps the pre-cutover regression fixtures executable.
// OpenDurableEngine never constructs it. The CLI and web server have no
// constructor or flag that uses it if native journal startup fails.
type legacyFixtureRuntime struct {
	resumeTurn func(*sessionRunner, *store.Store, string, string, context.Context, context.CancelFunc, *runningTurn) bool
	runTurn    func(*sessionRunner, context.Context, *store.Store, *preparedTurnRun)
	recover    func(*Engine, context.Context, string) (bool, error)
	sidePrompt func(*Engine, context.Context, context.CancelFunc, *store.Session, string, string, string, string, inference.SessionModelChoice, func(string, string)) (*SidePromptResult, error)
}

func newLegacyFixtureRuntime() *legacyFixtureRuntime {
	return &legacyFixtureRuntime{
		resumeTurn: resumeLegacyFixtureTurn,
		runTurn:    runLegacyFixtureTurn,
		recover:    (*Engine).recoverLegacyInterruptedTurns,
		sidePrompt: (*Engine).runFixtureSidePrompt,
	}
}

func resumeLegacyFixtureTurn(r *sessionRunner, s *store.Store, sessionID, turnID string, ctx context.Context, cancel context.CancelFunc, active *runningTurn) bool {
	if active.recoveredToolBatch != nil {
		defer r.ownTurnHeartbeat(ctx, sessionID, active.claimToken, cancel)()
		agentID, _ := r.resolveTurnIdentityForFinalize(ctx, s, sessionID, turnID)
		state := active.recoveredToolBatch
		r.runAgentLoopFromCheckpoint(ctx, s, turnID, sessionID, state.Checkpoint.Generation.Model, agentID, nil, nil, state.Checkpoint.Generation, state)
		return true
	}
	if active.recoveredGeneration != nil {
		defer r.ownTurnHeartbeat(ctx, sessionID, active.claimToken, cancel)()
		agentID, _ := r.resolveTurnIdentityForFinalize(ctx, s, sessionID, turnID)
		r.runAgentLoopFromCheckpoint(ctx, s, turnID, sessionID, active.recoveredGeneration.Model, agentID, nil, nil, active.recoveredGeneration)
		return true
	}
	if active.recoveredRetry != nil {
		defer r.ownTurnHeartbeat(ctx, sessionID, active.claimToken, cancel)()
		agentID, _ := r.resolveTurnIdentityForFinalize(ctx, s, sessionID, turnID)
		r.runAgentLoop(ctx, s, turnID, sessionID, active.recoveredRetry.Wait.Model, agentID, nil, active.recoveredRetry)
		return true
	}
	if active.recoveredTerminal != nil {
		defer r.ownTurnHeartbeat(ctx, sessionID, active.claimToken, cancel)()
		agentID, model := r.resolveTurnIdentityForFinalize(ctx, s, sessionID, turnID)
		decision := active.recoveredTerminal
		skipped := decision.Status == "failed" && decision.Payload["checkpoint_skip"] == store.ClosedToolBatchPhase
		if ((decision.Status == "cancelled" && decision.Payload["checkpoint_cancellation"] == store.ClosedToolBatchPhase) || skipped) && decision.Payload["checkpoint_cancellation_tools_settled"] != true {
			if err := r.settleClosedToolBatch(ctx, s, sessionID, turnID, skipped); err != nil {
				r.mu.Lock()
				active.terminalPending = true
				r.mu.Unlock()
				log.Printf("checkpoint cancellation requires recovery: %v", err)
				return true
			}
			decision.Payload["checkpoint_cancellation_tools_settled"] = true
		}
		r.finishTurnWithPayload(s, turnID, sessionID, agentID, model, decision.Status, decision.Message, decision.FailureKind, decision.Payload)
		if decision.Payload["checkpoint_cancellation"] != nil || decision.Payload["checkpoint_skip"] != nil {
			if row, err := s.GetTurn(context.WithoutCancel(ctx), turnID); err == nil && isTerminalSubTurnStatus(row.Status) {
				r.emitAgentEnd(ctx, s, sessionID, turnID, agentID, model)
			}
		}
		return true
	}
	return false
}

func runLegacyFixtureTurn(r *sessionRunner, ctx context.Context, s *store.Store, run *preparedTurnRun) {
	if run.turn.Metadata["operation"] == "manual_compaction" {
		r.runManualCompaction(ctx, run)
		return
	}
	if run.model != "bootstrap" && run.model != "test-model" && run.model != "" {
		r.runAgentLoop(ctx, s, run.turnID, run.sessionID, run.model, run.agentID, run.initialSteering)
		return
	}
	r.runShellTurn(ctx, s, run)
}

func installLegacyTestRuntime(e *Engine) *Engine {
	fixture := newLegacyFixtureRuntime()
	e.fixtureResume = fixture.resumeTurn
	e.fixtureRun = fixture.runTurn
	e.fixtureRecover = fixture.recover
	e.fixtureSidePrompt = fixture.sidePrompt
	return e
}

func newLegacyTestEngine(s *store.Store) *Engine {
	cfg := config.RuntimeConfig{DefaultModel: "bootstrap", Agents: config.AgentsConfig{List: []config.AgentConfig{{ID: "agent", Default: true, Model: "bootstrap"}}}, Session: config.SessionConfig{Dimensions: []string{"chat"}}}
	return newProjectionEngine(s, cfg, "", func(e *Engine) { installLegacyTestRuntime(e) })
}

func newLegacyTestEngineWithRuntimeConfig(s *store.Store, cfg config.RuntimeConfig, systemPrompt string) *Engine {
	return newProjectionEngine(s, cfg, systemPrompt, func(e *Engine) { installLegacyTestRuntime(e) })
}
