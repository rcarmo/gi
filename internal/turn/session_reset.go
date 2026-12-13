package turn

import (
	"context"
	"database/sql"
	"errors"

	"github.com/rcarmo/gi/internal/store"
)

// ResetSession admits an in-place history reset under the same runner lock used
// by submissions; busy requests remain durable until a safe execution boundary.
func (e *Engine) ResetSession(ctx context.Context, sessionID, text string) (bool, error) {
	r := e.runner(sessionID)
	r.mu.Lock()
	defer r.mu.Unlock()
	if e.durable != nil {
		session, err := e.store.GetSession(ctx, sessionID)
		if err != nil {
			return false, err
		}
		conversation, err := e.durable.Session(ctx, sessionID, e.durableSessionChange(session))
		if err != nil {
			return false, err
		}
		_, _, err = e.store.GetSessionActiveTurn(ctx, sessionID)
		busy := err == nil
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return false, err
		}
		if err := conversation.Reset(ctx, text); err != nil {
			return false, err
		}
		// The SDK queues a reset itself when busy. Do not create another
		// steering request in the application view.
		return busy, e.store.ResetContext(ctx, sessionID, store.NowID("reset"), text)
	}
	return e.store.RequestContextReset(ctx, sessionID, text)
}
