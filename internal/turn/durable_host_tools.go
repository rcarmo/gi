package turn

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/rcarmo/gi/internal/tools"
	goai "github.com/rcarmo/go-ai"
	"github.com/rcarmo/go-ai/durable"
)

// registerDurableHostTool adapts an application tool to native scheduler intent,
// validation, approval, cancellation and result settlement.
func (e *Engine) registerDurableHostTool(def tools.RegisteredTool) error {
	if def.CompletesTurn || def.StructuredExecutor != nil {
		return fmt.Errorf("tool %q requires a native durable adapter", def.Name)
	}
	var callers []string
	if def.ModelOnly {
		callers = []string{"model"}
	}
	return e.durableRegistry.Register(durable.ToolRegistration{
		Callers:        callers,
		Definition:     goai.Tool{Name: def.Name, Description: def.Description, Parameters: def.Parameters},
		Implementation: "gi.host." + def.Name, Version: 1, Deferred: def.Deferred, ReplaySafe: false,
		Execute: func(ctx context.Context, args any, api *durable.ToolAPI) (durable.ToolResult, error) {
			env, err := api.Environment(ctx)
			if err != nil {
				return durable.ToolResult{}, err
			}
			host, ok := env.(*durableToolEnvironment)
			if !ok || host.sessionID == "" {
				return durable.ToolResult{}, errors.New("tool invocation has no Gi session")
			}
			turnID, _, err := e.store.GetSessionActiveTurn(ctx, host.sessionID)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return durable.ToolResult{}, err
			}
			object, err := durableObjectArguments(args)
			if err != nil {
				return durable.ToolResult{}, err
			}
			var reply durable.ToolResult
			id := fmt.Sprintf("durable-%d", host.taskID)
			text, err := def.Executor(ctx, tools.ToolRuntime{
				Store: e.store, SessionID: host.sessionID, TurnID: turnID, WorkspaceRoot: host.Cwd(),
				ToolCallID: id, ToolOccurrenceID: id, OnOutput: api.SetOutput,
				PublishMessage: e.publishWidgetMessage, PublishPlan: e.PublishPlanChanged,
				AttachImage: func(mime string, data []byte) {
					reply.Blocks = append(reply.Blocks, goai.ContentBlock{Type: "image", MimeType: mime, Data: base64.StdEncoding.EncodeToString(data)})
				},
				SetDetails: func(details map[string]any) { reply.Details = durable.JSON(details) },
			}, goai.ToolCall{Type: "toolCall", ID: id, Name: def.Name, Arguments: object})
			if err != nil {
				return durable.ToolResult{}, err
			}
			reply.Content = text
			return reply, nil
		},
	})
}

func durableObjectArguments(args any) (map[string]any, error) {
	switch value := args.(type) {
	case durable.JSON:
		return map[string]any(value), nil
	case map[string]any:
		return value, nil
	default:
		return nil, errors.New("tool arguments must be a JSON object")
	}
}
