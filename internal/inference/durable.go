package inference

import (
	"context"
	"fmt"
	"strings"

	goai "github.com/rcarmo/go-ai"
	"github.com/rcarmo/go-ai/durable"
	"github.com/rcarmo/go-ai/oauth"
)

// DurableModelRef resolves a Gi model label to the identity stored in the
// durable journal. Ambiguous or missing model labels are not treated as shell
// invocations by the durable engine.
func DurableModelRef(defaultProvider, label string) (durable.ModelRef, error) {
	provider, id := splitModelLabel(defaultProvider, strings.TrimSpace(label))
	if provider == "" || id == "" {
		return durable.ModelRef{}, fmt.Errorf("model not found: %q", label)
	}
	return durable.ModelRef{Provider: goai.Provider(provider), ID: id}, nil
}

// DurableModel provides catalogue metadata; the SDK keeps transport fields
// local rather than writing them to its journal.
func DurableModel(provider goai.Provider, id string) *goai.Model {
	Init()
	model := goai.GetModel(provider, id)
	if model == nil || provider != goai.ProviderGitHubCopilot {
		return model
	}
	entries, err := loadAuthEntries()
	if err != nil {
		return model
	}
	entry, found := entries[string(provider)]
	if !found {
		return model
	}
	copy := *model
	copy.BaseURL = oauth.GetGitHubCopilotBaseURL(entry.Access, entry.EnterpriseURL)
	return &copy
}

// DurableRequestOptions resolves credentials for each attempt, including
// attempts after reopening a journal. Only authentication is supplied here;
// behavioural options belong to durable agent settings.
func DurableRequestOptions(ctx context.Context, model durable.ModelRef) (*goai.StreamOptions, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Resolve the endpoint before refreshing credentials. If the refresh
	// changes tenancy, fail this attempt rather than sending the new token
	// to the endpoint the scheduler already resolved.
	catalogue := DurableModel(model.Provider, model.ID)
	key, endpoint, err := loadAuth(string(model.Provider))
	if err != nil {
		return nil, fmt.Errorf("authenticate %s: %w", model.Provider, err)
	}
	if endpoint != "" {
		if catalogue == nil || strings.TrimRight(catalogue.BaseURL, "/") != strings.TrimRight(endpoint, "/") {
			return nil, fmt.Errorf("provider %s requires a dynamic endpoint not available in durable mode", model.Provider)
		}
	}
	return &goai.StreamOptions{APIKey: key}, nil
}
