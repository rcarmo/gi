package turn

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/rcarmo/go-ai/durable"
)

func (r *sessionRunner) waitDurableTurn(ctx context.Context, run *preparedTurnRun, conversation *durable.ConversationHandle, submission *durable.SubmissionHandle) (durable.Settlement, error) {
	waitCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	type outcome struct {
		value durable.Settlement
		err   error
	}
	settled := make(chan outcome, 1)
	go func() {
		value, err := submission.Wait(waitCtx)
		settled <- outcome{value, err}
	}()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case result := <-settled:
			return result.value, result.err
		case <-ctx.Done():
			return durable.Settlement{}, ctx.Err()
		case <-ticker.C:
			if err := r.forwardDurableSteering(ctx, run, conversation); err != nil && ctx.Err() == nil {
				log.Printf("durable steering %s: %v", run.turnID, err)
			}
		}
	}
}

// forwardDurableSteering preserves the frontend's pending row until the SDK
// accepts it. The row ID is a journal request key, so retrying the transfer
// cannot submit a second user message.
func (r *sessionRunner) forwardDurableSteering(ctx context.Context, run *preparedTurnRun, conversation *durable.ConversationHandle) error {
	input, err := r.store.NextDurableSteering(ctx, run.sessionID, run.turnID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if input.Payload["kind"] == "context_reset" {
		return nil // An idle continuation owns this boundary, not the live generation.
	}
	payload := cloneMap(input.Payload)
	if payload == nil {
		payload = make(map[string]any)
	}
	payload["kind"], payload["turn_id"], payload["steering"] = "chat", run.turnID, true
	if len(input.Media) != 0 {
		payload["media"] = input.Media
	}
	msg := r.userMessageWithProviderSafeMedia(ctx, run.sessionID, input.Content, payload)
	_, err = conversation.Submit(ctx, durable.Input{
		RequestID: fmt.Sprintf("gi-steering-%d", input.ID),
		Blocks:    msg.Content, WhenBusy: "steer", WhenIdle: "reject",
	})
	if errors.Is(err, durable.ErrConversationIdle) {
		return nil // Let the application launch it as the next standalone turn.
	}
	if err != nil {
		return err
	}
	if err := r.store.ConfirmDurableSteering(ctx, run.sessionID, run.turnID, input, payload); err != nil {
		return err
	}
	r.engine.broadcast(run.sessionID, map[string]any{"type": "steering_dequeued", "chat_jid": "gi:" + run.sessionID, "count": 1})
	return nil
}
