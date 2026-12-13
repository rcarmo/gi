package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/rcarmo/gi/internal/config"
	"github.com/rcarmo/gi/internal/store"
	"github.com/rcarmo/gi/internal/turn"
	goai "github.com/rcarmo/go-ai"
	"github.com/rcarmo/go-ai/durable"
)

func openWebDurableFixture(t *testing.T, s *store.Store, cfg config.RuntimeConfig) *turn.Engine {
	t.Helper()
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Role    string `json:"role"`
				Content any    `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		prompt := "fixture"
		for i := len(body.Messages) - 1; i >= 0; i-- {
			if body.Messages[i].Role == "user" {
				if text, ok := body.Messages[i].Content.(string); ok {
					prompt = text
				} else {
					raw, _ := json.Marshal(body.Messages[i].Content)
					prompt = string(raw)
				}
				break
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		chunk, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"index": 0, "delta": map[string]any{"role": "assistant", "content": "Gi received: " + prompt}, "finish_reason": nil}}})
		fmt.Fprintf(w, "data: %s\n\n", chunk)
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(provider.Close)
	models := map[string]*goai.Model{}
	for _, id := range []string{cfg.DefaultModel, "test-model", "bootstrap"} {
		if id != "" {
			models[id] = &goai.Model{ID: id, Provider: goai.Provider(cfg.DefaultProvider), Api: goai.ApiOpenAICompletions, BaseURL: provider.URL, ContextWindow: 8192, MaxTokens: 256}
		}
	}
	engine, err := turn.OpenDurableEngineWithOptions(context.Background(), s, cfg, filepath.Join(t.TempDir(), "turns.sqlite"), durable.Options{
		Settings: func() *durable.HarnessSettings {
			disabled := false
			return &durable.HarnessSettings{Retry: &durable.RetrySettings{Enabled: &disabled}}
		}(),
		Models: func(p goai.Provider, id string) *goai.Model {
			if string(p) != cfg.DefaultProvider {
				return nil
			}
			return models[id]
		},
		RequestOptions: func(context.Context, durable.ModelRef) (*goai.StreamOptions, error) {
			return &goai.StreamOptions{APIKey: "fixture"}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = engine.Close() })
	return engine
}
