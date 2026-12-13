package turn

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"

	gimcp "github.com/rcarmo/gi/internal/mcp"
	"github.com/rcarmo/gi/internal/tools"
	goai "github.com/rcarmo/go-ai"
	"github.com/rcarmo/go-ai/durable"
	durabletools "github.com/rcarmo/go-ai/durable/tools"
)

type durableToolEnvironment struct {
	*durabletools.Env
	sessionID string
	taskID    durable.ID
}

// Register the discovered MCP endpoint in the durable scheduler. The
// application registry retains tool metadata for settings and scripting.
func (e *Engine) registerDurableMCPTool(mt mcpTool, definition tools.RegisteredTool) error {
	server, name := mt.Server, mt.Tool.Name
	return e.durableRegistry.Register(durable.ToolRegistration{
		Definition: goai.Tool{Name: definition.Name, Description: definition.Description, Parameters: definition.Parameters},
		Namespace:  &durable.ToolNamespace{Name: server}, Deferred: definition.Deferred,
		Implementation: fmt.Sprintf("gi.mcp.%s", definition.Name), Version: 1,
		// MCP does not guarantee idempotency, even for an annotated read-only tool.
		ReplaySafe: false,
		Execute: func(ctx context.Context, args any, api *durable.ToolAPI) (durable.ToolResult, error) {
			env, err := api.Environment(ctx)
			if err != nil {
				return durable.ToolResult{}, err
			}
			host, ok := env.(*durableToolEnvironment)
			if !ok || host.sessionID == "" {
				return durable.ToolResult{}, errors.New("MCP invocation has no Gi session")
			}
			object, err := durableObjectArguments(args)
			if err != nil {
				return durable.ToolResult{}, err
			}
			result, err := e.mcp.manager.CallTool(ctx, server, name, nonNilArgs(object))
			if err != nil {
				return durable.ToolResult{}, err
			}
			converted := gimcp.ConvertResult(server, name, result, gimcp.ConvertOptions{
				Save: e.mcpSaver(ctx, host.sessionID), ReadableResources: e.mcp.manager.HasResources(server), AttachImages: true,
			})
			reply := durable.ToolResult{Content: converted.Text, IsError: converted.IsError}
			for _, image := range converted.Images {
				reply.Blocks = append(reply.Blocks, goai.ContentBlock{Type: "image", MimeType: image.MIMEType, Data: base64.StdEncoding.EncodeToString(image.Data)})
			}
			// Codemode uses the same public CallToolResult envelope as scripts.
			raw, err := json.Marshal(result)
			if err != nil {
				return durable.ToolResult{}, err
			}
			var structured durable.JSON
			if err := json.Unmarshal(raw, &structured); err != nil {
				return durable.ToolResult{}, err
			}
			delete(structured, "_meta")
			reply.StructuredOutput, reply.HasStructuredOutput = structured, true
			return reply, nil
		},
	})
}
