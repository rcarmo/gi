// Package turnruntime opens Gi's durable turn engine.
package turnruntime

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/rcarmo/go-ai/durable"
)

// Open opens a Gi durable journal. The caller supplies the new journal path;
// this function never opens or converts Gi's old turn store. The returned
// Harness owns the journal and must be closed by the caller.
func Open(ctx context.Context, path string, options durable.Options) (*durable.Harness, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("durable journal path is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	journal, err := durable.OpenSQLite(path, durable.SQLiteOptions{ReadOnly: options.ReadOnly})
	if err != nil {
		return nil, fmt.Errorf("open durable journal: %w", err)
	}
	harness, err := durable.Open(ctx, journal, options)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("open durable harness: %w", err), journal.Close(context.WithoutCancel(ctx)))
	}
	return harness, nil
}
