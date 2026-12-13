package inference

import (
	"os"
	"path/filepath"
	"testing"

	goai "github.com/rcarmo/go-ai"
	"github.com/rcarmo/go-ai/durable"
)

func TestDurableCopilotUsesCredentialScopedEndpoint(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GI_CODING_AGENT_DIR", dir)
	const token = "tid=fixture;proxy-ep=proxy.enterprise.githubcopilot.com"
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(`{"github-copilot":{"type":"oauth","access":"`+token+`","expires":9000000000000,"enterpriseUrl":"ghe.example.com"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	Init()
	const id = "durable-copilot-endpoint-fixture"
	goai.RegisterModel(&goai.Model{ID: id, Provider: goai.ProviderGitHubCopilot, BaseURL: "https://api.githubcopilot.com"})
	model := DurableModel(goai.ProviderGitHubCopilot, id)
	if model == nil || model.BaseURL != "https://api.enterprise.githubcopilot.com" {
		t.Fatal("durable model did not use the Copilot tenant endpoint")
	}
	if got := goai.GetModel(goai.ProviderGitHubCopilot, id).BaseURL; got != "https://api.githubcopilot.com" {
		t.Fatalf("credential-scoped endpoint changed the global catalogue: %s", got)
	}
	options, err := DurableRequestOptions(t.Context(), durable.ModelRef{Provider: goai.ProviderGitHubCopilot, ID: id})
	if err != nil || options.APIKey != token {
		t.Fatalf("durable Copilot request options did not accept the stored token: %v", err)
	}
}
