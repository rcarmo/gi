// Package toolargs bridges the SDK's arbitrary JSON tool calls and Gi's
// object-only tool definitions.
package toolargs

import goai "github.com/rcarmo/go-ai"

func Object(value any) map[string]any {
	args, _ := value.(map[string]any)
	return args
}

// Diagnostic validates the object-only boundary without treating a scalar or
// array as an empty argument object. Nil is accepted as omitted arguments.
func Diagnostic(call goai.ToolCall) string {
	if call.ArgumentsError != "" {
		return call.ArgumentsError
	}
	if _, ok := call.Arguments.(map[string]any); !ok && call.Arguments != nil {
		return "expected a JSON object"
	}
	return ""
}

func Block(call goai.ToolCall) goai.ContentBlock {
	return goai.ContentBlock{
		Type: "toolCall", ID: call.ID, Name: call.Name,
		Arguments: Object(call.Arguments), ArgumentsError: Diagnostic(call),
		ThoughtSignature: call.ThoughtSignature, ThoughtSignaturePresent: call.ThoughtSignaturePresent,
		Namespace: call.Namespace, NamespacePresent: call.NamespacePresent,
	}
}
