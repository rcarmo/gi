package turn

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"strconv"
	"time"

	"github.com/rcarmo/gi/internal/compaction"
	"github.com/rcarmo/gi/internal/store"
	goai "github.com/rcarmo/go-ai"
	"github.com/rcarmo/go-ai/durable"
)

// A hook sees the actual prefix selected by the native compactor and runs
// before any potentially blocking approval or summary work. Project only
// foreground compactions owned by the active Gi turn.
func (e *Engine) startAutomaticCompactionView(ctx context.Context, sessionID, turnID, claim string, task durable.ID, reason string, messages []goai.Message) {
	if claim == "" || task == 0 || reason == "manual" || reason == "background" {
		return
	}
	if _, err := e.store.BeginCompaction(store.WithTurnWriter(ctx, sessionID, turnID, claim), sessionID, turnID, map[string]any{
		"durable_task": durableEntryString(task), "reason": reason,
		"tokens_before": compaction.EstimateMessagesTokens(messages), "tokens_source": "estimate",
	}); err != nil {
		if !errors.Is(err, store.ErrCompactionInactive) && ctx.Err() == nil {
			log.Printf("project automatic compaction start for %s: %v", turnID, err)
		}
		return
	}
	e.broadcast(sessionID, map[string]any{"type": "compaction_started", "chat_jid": "gi:" + sessionID, "turn_id": turnID})
}

// Use the latest started record and the matching terminal native task. The
// SDK owns the summary and context boundary; Gi writes its disposable view
// only after that outcome is durable. A cancelled turn may stop the watcher
// before the final native event, in which case the caller settles the view.
func (r *sessionRunner) finishAutomaticCompactionView(ctx context.Context, run *preparedTurnRun, conversation durable.ID, expectedTask durable.ID, cancelled bool) {
	if r.engine.closing.Load() {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	sequence, taskText, err := r.store.PendingProjectedCompaction(ctx, run.sessionID, run.turnID)
	if errors.Is(err, sql.ErrNoRows) {
		return
	}
	if err != nil {
		log.Printf("read automatic compaction view for %s: %v", run.turnID, err)
		return
	}
	taskID, err := strconv.ParseUint(taskText, 10, 64)
	if err != nil || taskID == 0 || (expectedTask != 0 && durable.ID(taskID) != expectedTask) {
		return
	}
	outcome, summary := "cancelled", ""
	if !cancelled {
		task, taskErr := r.engine.durable.WaitForTask(ctx, durable.ID(taskID))
		outcome = "failed"
		if taskErr == nil && task.State.Outcome != nil {
			switch task.State.Outcome.Status {
			case "completed":
				if result := task.State.Outcome.Result; result != nil {
					if object, ok := result.Value.(map[string]any); ok && len(object) == 0 {
						outcome = "suppressed"
					} else if text, err := r.projectedCompactionSummary(ctx, conversation, result); err == nil {
						outcome, summary = "completed", text
					}
				}
			case "aborted", "cancelled":
				outcome = "cancelled"
			}
		}
	}
	payload := map[string]any{"durable_task": taskText, "operation": "automatic_compaction"}
	if outcome == "suppressed" {
		payload["detail"] = "The before-compact hook suppressed this attempt."
	}
	committed, err := r.store.FinishProjectedCompaction(ctx, run.sessionID, run.turnID, sequence, outcome, summary, payload)
	if err != nil {
		if !errors.Is(err, store.ErrCompactionInactive) {
			log.Printf("project automatic compaction outcome for %s: %v", run.turnID, err)
		}
		return
	}
	r.engine.broadcast(run.sessionID, map[string]any{"type": "compaction_" + committed, "chat_jid": "gi:" + run.sessionID, "turn_id": run.turnID})
}
