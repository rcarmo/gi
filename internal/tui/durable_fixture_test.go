package tui

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/rcarmo/gi/internal/config"
	"github.com/rcarmo/gi/internal/inference"
	"github.com/rcarmo/gi/internal/store"
	"github.com/rcarmo/gi/internal/turn"
	goai "github.com/rcarmo/go-ai"
	"github.com/rcarmo/go-ai/durable"
)

func openFixtureDurableEngine(t *testing.T, s *store.Store, cfg config.RuntimeConfig, systemPrompt string) *turn.Engine {
	t.Helper()
	cfg.SystemPrompt = systemPrompt
	engine, err := turn.OpenDurableEngineWithOptions(context.Background(), s, cfg, filepath.Join(t.TempDir(), "turns.sqlite"), durable.Options{
		Models: func(provider goai.Provider, id string) *goai.Model {
			if model := inference.DurableModel(provider, id); model != nil {
				return model
			}
			if id == "bootstrap" || id == "test-model" {
				return &goai.Model{ID: id, Provider: provider, Api: goai.ApiOpenAICompletions, BaseURL: "http://127.0.0.1:1", ContextWindow: 8192, MaxTokens: 256}
			}
			return nil
		},
		RequestOptions: func(context.Context, durable.ModelRef) (*goai.StreamOptions, error) {
			return &goai.StreamOptions{APIKey: "fixture-only"}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return engine
}
