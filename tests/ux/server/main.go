// Isolated acceptance server. Only the provider is deterministic; HTTP, SSE,
// queue admission, inference checkpoints and SQLite are the production paths.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/rcarmo/gi/internal/config"
	"github.com/rcarmo/gi/internal/httpserver"
	"github.com/rcarmo/gi/internal/inference"
	"github.com/rcarmo/gi/internal/store"
	"github.com/rcarmo/gi/internal/turn"
	"github.com/rcarmo/gi/internal/web"
	goai "github.com/rcarmo/go-ai"
	"github.com/rcarmo/go-ai/durable"
)

func main() {
	stopProfiles := startSidePromptProfiles()
	defer stopProfiles()
	// Bind once before choosing fixture-only passkey origins or loading config.
	addr := os.Getenv("GI_UX_LISTEN")
	if addr == "" {
		addr = "127.0.0.1:19092"
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("UX listen: %v", err)
	}
	defer listener.Close()
	origin := "http://" + listener.Addr().String()
	if os.Getenv("GI_UX_PASSKEY_ORIGIN") == "localhost" {
		origin = fmt.Sprintf("http://localhost:%d", listener.Addr().(*net.TCPAddr).Port)
	}
	dir := os.Getenv("GI_UX_STATE_DIR")
	if dir == "" {
		dir, err = os.MkdirTemp("", "gi-steer-ux-")
		if err != nil {
			log.Fatal(err)
		}
		defer os.RemoveAll(dir)
	}
	// Never read or write operator credentials.
	os.Setenv("HOME", dir)
	os.MkdirAll(filepath.Join(dir, ".pi", "agent"), 0700)
	if err = os.WriteFile(filepath.Join(dir, ".pi", "agent", "auth.json"), []byte(`{"ux-local":{"type":"api_key","key":"fixture-only","apiKey":"fixture-only"}}`), 0600); err != nil {
		log.Fatal(err)
	}
	gates := os.Getenv("GI_UX_QUEUE_GATES")
	if gates == "" {
		log.Fatal("GI_UX_QUEUE_GATES required")
	}
	var mu sync.Mutex
	seen := map[string]bool{}
	gatePattern := regexp.MustCompile(`UX steer gate:([a-zA-Z0-9_-]+)`)
	toolGatePattern := regexp.MustCompile(`^UX queue gate:([a-zA-Z0-9_-]+)$`)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if os.Getenv("GI_UX_PROVIDERS") != "" && r.Header.Get("Authorization") != "Bearer gi-fixture-provider-key" {
			http.Error(w, "fixture credential missing", http.StatusUnauthorized)
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		raw, _ := json.Marshal(body)
		matches := gatePattern.FindAllStringSubmatch(string(raw), -1)
		var match []string
		if len(matches) > 0 {
			match = matches[len(matches)-1]
		}
		w.Header().Set("Content-Type", "text/event-stream")
		emit := func(v any) { b, _ := json.Marshal(v); fmt.Fprintf(w, "data: %s\n\n", b); w.(http.Flusher).Flush() }
		if os.Getenv("GI_UX_TOOL_TERMINAL") != "" {
			var prompt string
			if messages, ok := body["messages"].([]any); ok {
				for _, entry := range messages {
					message, _ := entry.(map[string]any)
					switch message["role"] {
					case "user":
						prompt, _ = message["content"].(string)
						if blocks, ok := message["content"].([]any); ok {
							var text strings.Builder
							for _, raw := range blocks {
								if block, ok := raw.(map[string]any); ok {
									if part, ok := block["text"].(string); ok {
										text.WriteString(part)
									}
								}
							}
							prompt = text.String()
						}
					case "tool":
						prompt = "" // This request follows execution of the selected tool.
					}
				}
			}
			command := ""
			if match := toolGatePattern.FindStringSubmatch(prompt); len(match) > 1 {
				path := "'" + strings.ReplaceAll(filepath.Join(gates, match[1]), "'", "'\"'\"'") + "'"
				command = "printf 'Gi received: %s\\n' 'Queue gate streaming preview'; i=0; while [ ! -f " + path + " ] && [ \"$i\" -lt 400 ]; do sleep 0.1; i=$((i+1)); done"
			} else if prompt == "UX tool fail: native error" {
				command = "printf 'native tool fixture failure\\n' >&2; exit 7"
			}
			if command != "" {
				args, _ := json.Marshal(map[string]string{"command": command})
				call := map[string]any{"index": 0, "id": fmt.Sprintf("call-%d", time.Now().UnixNano()), "type": "function", "function": map[string]any{"name": "bash", "arguments": string(args)}}
				emit(map[string]any{"choices": []any{map[string]any{"index": 0, "delta": map[string]any{"role": "assistant", "tool_calls": []any{call}}, "finish_reason": "tool_calls"}}})
				fmt.Fprint(w, "data: [DONE]\n\n")
				return
			}
		}
		if os.Getenv("GI_UX_SIDE_PROMPT") != "" && serveSidePrompt(w, r, body, emit) {
			return
		}
		if os.Getenv("GI_UX_MESSAGE_RETRIEVAL") != "" && serveMessageRetrieval(w, body, emit) {
			return
		}
		if os.Getenv("GI_UX_DIRECT_REPLY_STEER") != "" && serveDirectReplySteer(w, body, gates, emit) {
			return
		}
		content := "provider checkpoint"
		if strings.Contains(string(raw), "UX preview expand") && len(match) > 1 {
			lines := func(kind string, start, end int) string {
				if strings.Contains(string(raw), "UX preview wrapped") {
					if start == 1 {
						return kind + " " + strings.Repeat("wrapped ", 65) + "end-initial"
					}
					return " " + strings.Repeat("streamed ", 300) + "end-streamed"
				}
				var text strings.Builder
				for i := start; i <= end; i++ {
					if i > start {
						text.WriteString("\n")
					}
					fmt.Fprintf(&text, "%s line %02d  ", kind, i)
				}
				return text.String()
			}
			delta := func(thought, draft string) {
				emit(map[string]any{"id": "fixture", "object": "chat.completion.chunk", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{"role": "assistant", "reasoning_content": thought, "content": draft}, "finish_reason": nil}}})
			}
			delta(lines("Thought", 1, 12), lines("Draft", 1, 12))
			// The native durable progress publisher trails provider chunks by
			// 100ms. Mark the fixture ready only after that initial snapshot has
			// had a complete publication window, so the next gate adds a fresh
			// delta instead of racing/coalescing into the initial chunk.
			select {
			case <-r.Context().Done():
				return
			case <-time.After(150 * time.Millisecond):
			}
			if err := os.WriteFile(filepath.Join(gates, match[1]+".ready"), []byte("ready"), 0600); err != nil {
				return
			}
			tick := time.NewTicker(20 * time.Millisecond)
			defer tick.Stop()
			deadline := time.After(55 * time.Second)
		stage:
			for {
				select {
				case <-r.Context().Done():
					return
				case <-deadline:
					return
				case <-tick.C:
					if _, err := os.Stat(filepath.Join(gates, match[1]+".more")); err == nil {
						break stage
					}
				}
			}
			separator := "\n"
			if strings.Contains(string(raw), "UX preview wrapped") {
				separator = ""
			}
			delta(separator+lines("Thought", 13, 16), separator+lines("Draft", 13, 16))
			content = ""
		} else if strings.Contains(string(raw), "UX status panels") {
			// Interactive links reach the unchanged status component through the
			// real provider parser and native thought/draft SSE path.
			emit(map[string]any{"id": "fixture", "object": "chat.completion.chunk", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{"role": "assistant", "reasoning_content": "Native thought [details](https://example.invalid/thought)"}, "finish_reason": nil}}})
			content = "Native draft [details](https://example.invalid/draft)"
		}
		if os.Getenv("GI_UX_BASIC_HTTP") != "" {
			content = fmt.Sprintf("Provider model %v: %s", body["model"], content)
		}
		if os.Getenv("GI_UX_THINKING") != "" {
			effort, ok := body["reasoning_effort"]
			if !ok {
				effort = "absent"
			}
			content = fmt.Sprintf("Provider model %v thinking %v: %s", body["model"], effort, content)
		}
		emit(map[string]any{"id": "fixture", "object": "chat.completion.chunk", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{"role": "assistant", "content": content}, "finish_reason": nil}}})
		if len(match) > 1 {
			token := match[1]
			mu.Lock()
			first := !seen[token]
			seen[token] = true
			mu.Unlock()
			if first {
				deadline := time.After(55 * time.Second)
				tick := time.NewTicker(20 * time.Millisecond)
				defer tick.Stop()
				updatedPreview := false
			wait:
				for {
					select {
					case <-r.Context().Done():
						return
					case <-deadline:
						break wait
					case <-tick.C:
						if strings.Contains(string(raw), "UX preview expand") && !updatedPreview {
							if _, err := os.Stat(filepath.Join(gates, token+".expanded")); err == nil {
								emit(map[string]any{"id": "fixture", "object": "chat.completion.chunk", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{"reasoning_content": "\nThought line 17  \nThought line 18  \nThought line 19  \nThought line 20  ", "content": "\nDraft line 17  \nDraft line 18  \nDraft line 19  \nDraft line 20  "}, "finish_reason": nil}}})
								updatedPreview = true
							}
						}
						if _, err := os.Stat(filepath.Join(gates, token)); err == nil {
							break wait
						}
					}
				}
			}
		}
		// Reflect only user messages as proof of actual second-request delivery.
		var users []string
		if messages, ok := body["messages"].([]any); ok {
			for _, entry := range messages {
				m, _ := entry.(map[string]any)
				if m["role"] == "user" {
					b, _ := json.Marshal(m["content"])
					users = append(users, string(b))
				}
			}
		}
		if os.Getenv("GI_UX_COMPACTION") != "" {
			time.Sleep(50 * time.Millisecond)
		}
		// Meter scenarios select their fixture measurement in the latest user
		// request. Usage still crosses the real provider/parser/persistence path.
		tokens := 100
		if (os.Getenv("GI_UX_METER") != "" || os.Getenv("GI_UX_COMPACTION") != "") && len(users) > 0 {
			marker := regexp.MustCompile(`UX meter tokens:(\d+)`).FindStringSubmatch(users[len(users)-1])
			if len(marker) > 1 {
				if n, err := strconv.Atoi(marker[1]); err == nil && n >= 0 && n <= 4_000_000 {
					tokens = n
				}
			}
		}
		emit(map[string]any{"id": "fixture", "object": "chat.completion.chunk", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{"content": "\nreceived:" + strings.Join(users, "|")}, "finish_reason": "stop"}}, "usage": map[string]any{"prompt_tokens": tokens, "completion_tokens": 20, "total_tokens": tokens + 20}})
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer provider.Close()
	inference.Init()
	goai.RegisterModel(&goai.Model{ID: "gate", Name: "Local UX Gate", Provider: goai.Provider("ux-local"), Api: goai.ApiOpenAICompletions, BaseURL: provider.URL, Input: []string{"text"}, ContextWindow: 32000, MaxTokens: 1024})
	if os.Getenv("GI_UX_INDEX_CONFIG") != "" {
		// Seed an actual startup settings file; do not fabricate index state or
		// bypass config.Load/production scan, worker, or HTTP routes.
		if err := os.MkdirAll(filepath.Join(dir, "docs"), 0700); err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".pi", "settings.json"), []byte(`{"workspaceIndex":{"extraRoots":["docs"],"extraExtensions":["nim"],"optionalRoots":["notes",".pi/skills"]}}`), 0600); err != nil {
			log.Fatal(err)
		}
	}
	cfg := config.Load(dir)
	if os.Getenv("GI_UX_PASSKEY_ORIGIN") == "localhost" {
		cfg.Passkeys.RPID = "localhost"
		cfg.Passkeys.Origins = []string{origin}
	}
	cfg.DefaultModel = "ux-local/gate"
	cfg.EnabledModels = []string{"ux-local/gate", "test-model", "bootstrap"}
	if os.Getenv("GI_UX_BASIC_HTTP") != "" {
		goai.RegisterModel(&goai.Model{ID: "alternate", Name: "UX Alternate", Provider: "ux-local", Api: goai.ApiOpenAICompletions, BaseURL: provider.URL, ContextWindow: 32000, MaxTokens: 1024})
		cfg.EnabledModels = append(cfg.EnabledModels, "ux-local/alternate")
	}
	if os.Getenv("GI_UX_THINKING") != "" {
		low, high := "low", "high"
		goai.RegisterModel(&goai.Model{ID: "reasoner", Name: "Local reasoning fixture", Provider: "ux-local", Api: goai.ApiOpenAICompletions, BaseURL: provider.URL, ContextWindow: 32000, MaxTokens: 1024, Reasoning: true, ThinkingLevelMap: map[goai.ModelThinkingLevel]*string{"off": nil, "minimal": nil, "low": &low, "medium": nil, "high": &high}})
		cfg.EnabledModels = append(cfg.EnabledModels, "ux-local/reasoner")
		if os.Getenv("GI_UX_THINKING_DEFAULT") != "" {
			cfg.DefaultModel = "reasoner"
		}
	}
	if os.Getenv("GI_UX_CONTEXT") != "" {
		for _, entry := range []struct {
			id     string
			window int
		}{{"small", 80}, {"equal", 100}, {"large", 200}} {
			goai.RegisterModel(&goai.Model{ID: entry.id, Name: entry.id, Provider: goai.Provider("ux-local"), Api: goai.ApiOpenAICompletions, BaseURL: provider.URL, Input: []string{"text"}, ContextWindow: entry.window, MaxTokens: 32})
			cfg.EnabledModels = append(cfg.EnabledModels, "ux-local/"+entry.id)
		}
	}
	if os.Getenv("GI_UX_MODEL_PICKER") != "" {
		for _, id := range []string{"pine", "piper", "pine-small", "oak-01", "oak-02", "oak-03", "oak-04", "oak-05", "oak-06", "oak-07", "oak-08"} {
			window := 32000
			if id == "pine-small" {
				window = 80
			}
			goai.RegisterModel(&goai.Model{ID: id, Name: "Forest " + id, Provider: goai.Provider("ux-local"), Api: goai.ApiOpenAICompletions, BaseURL: provider.URL, Input: []string{"text"}, ContextWindow: window, MaxTokens: 32})
			cfg.EnabledModels = append(cfg.EnabledModels, "ux-local/"+id)
		}
		goai.RegisterModel(&goai.Model{ID: "ux-local/pine-shadow", Name: "Substring match", Provider: goai.Provider("aux-local"), Api: goai.ApiOpenAICompletions, BaseURL: provider.URL, Input: []string{"text"}, ContextWindow: 32000, MaxTokens: 32})
		cfg.EnabledModels = append(cfg.EnabledModels, "aux-local/ux-local/pine-shadow")
	}
	if os.Getenv("GI_UX_SETTINGS_CATALOGUE") != "" {
		for i := 0; i < 60; i++ {
			id := fmt.Sprintf("settings-%02d", i)
			goai.RegisterModel(&goai.Model{ID: id, Name: id, Provider: goai.Provider("ux-local"), Api: goai.ApiOpenAICompletions, BaseURL: provider.URL, Input: []string{"text"}, ContextWindow: 32000, MaxTokens: 32})
			cfg.EnabledModels = append(cfg.EnabledModels, "ux-local/"+id)
		}
	}
	if os.Getenv("GI_UX_METER") != "" {
		goai.RegisterModel(&goai.Model{ID: "meter", Name: "Meter", Provider: goai.Provider("ux-local"), Api: goai.ApiOpenAICompletions, BaseURL: provider.URL, Input: []string{"text"}, ContextWindow: 2_000_000, MaxTokens: 32})
		cfg.EnabledModels = append(cfg.EnabledModels, "ux-local/meter")
		cfg.DefaultModel = "ux-local/meter"
	}
	cfg.DefaultProvider = "ux-local"
	if os.Getenv("GI_UX_PROVIDERS") != "" {
		goai.RegisterModel(&goai.Model{ID: "gi-key-fixture", Name: "Local key fixture", Provider: goai.Provider("openai"), Api: goai.ApiOpenAICompletions, BaseURL: provider.URL, Input: []string{"text"}, ContextWindow: 32000, MaxTokens: 1024})
		cfg.EnabledModels = []string{"openai/gi-key-fixture"}
		cfg.DefaultProvider = "openai"
		cfg.DefaultModel = "openai/gi-key-fixture"
	}
	cfg.SystemPrompt = "Local acceptance fixture. Answer user messages."
	cfg.WorkspaceRoot = dir
	s, err := store.Open(filepath.Join(dir, "gi.db"))
	if err != nil {
		log.Fatal(err)
	}
	defer s.Close()
	if os.Getenv("GI_UX_OUTCOMES") != "" {
		ctx := context.Background()
		if _, err := s.CreateSession(ctx, "outcome-fixture", "Outcome", map[string]any{"model": "test-model"}); err != nil {
			log.Fatal(err)
		}
		if _, err := s.CreateTurnWithStatus(ctx, "outcome-turn", "outcome-fixture", "running", "Native recovered outcome proof", map[string]any{"intent": "prompt", "model": "test-model"}); err != nil {
			log.Fatal(err)
		}
		if err := s.UpdateTurnStatusAndPhase(ctx, "outcome-turn", "running", "compacting"); err != nil {
			log.Fatal(err)
		}
		if ok, err := s.ClaimSessionActiveTurn(ctx, "outcome-fixture", "outcome-turn", "old-process", "outcome-claim"); err != nil || !ok {
			log.Fatal("claim fixture: ", err)
		}
		if _, err := s.DB().ExecContext(ctx, `update session_active_turns set updated_at='2000-01-01T00:00:00Z' where session_id='outcome-fixture'`); err != nil {
			log.Fatal(err)
		}
	}
	if os.Getenv("GI_UX_CARD_IDENTITY") != "" {
		if _, err := s.CreateSession(context.Background(), "card-identity-fixture", "Card identity", map[string]any{"model": "test-model"}); err != nil {
			log.Fatal(err)
		}
		valid := map[string]any{"type": "adaptive_card_submission", "card_id": "card-1", "source_post_id": 42, "submitted_at": "2026-09-28T12:00:00.000Z", "action_type": "Action.Submit"}
		for i := 0; i < 8; i++ {
			block := make(map[string]any, len(valid))
			for key, value := range valid {
				block[key] = value
			}
			switch i {
			case 1:
				block["card_id"] = "   "
			case 2:
				block["card_id"] = strings.Repeat("x", 257)
			case 3:
				block["source_post_id"] = 0
			case 4:
				block["source_post_id"] = 9007199254740992
			case 5:
				block["submitted_at"] = "invalid"
			case 6:
				block["action_type"] = "Action.OpenUrl"
			case 7:
				block["card_id"] = "legacy-card"
				delete(block, "action_type")
			}
			payload := map[string]any{"content_blocks": []any{block}}
			if err := s.AddMessage(context.Background(), fmt.Sprintf("identity-message-%d", i), "card-identity-fixture", "assistant", fmt.Sprintf("Submission identity fixture %d", i), payload); err != nil {
				log.Fatal(err)
			}
		}
	}
	if os.Getenv("GI_UX_WIDGETS") != "" {
		if _, err := s.CreateSession(context.Background(), "widget-fixture", "Stored widgets", map[string]any{"model": "test-model"}); err != nil {
			log.Fatal(err)
		}
		for i, artifact := range []map[string]any{
			{"kind": "html", "html": ""},
			{"kind": "html", "html": "<p>Stored HTML proof</p>"},
			{"kind": "svg", "svg": ""},
			{"kind": "svg", "svg": `<svg xmlns="http://www.w3.org/2000/svg"><text y="20">Stored SVG proof</text></svg>`},
		} {
			payload := map[string]any{"content_blocks": []any{map[string]any{
				"type": "generated_widget", "widget_id": fmt.Sprintf("persisted-%d", i),
				"title": fmt.Sprintf("Stored widget %d", i), "capabilities": []string{"interactive"}, "artifact": artifact,
			}}}
			if err := s.AddMessage(context.Background(), fmt.Sprintf("widget-message-%d", i), "widget-fixture", "assistant", "Widget artifact fixture", payload); err != nil {
				log.Fatal(err)
			}
		}
	}
	if os.Getenv("GI_UX_LINKS") != "" {
		if _, err := s.CreateSession(context.Background(), "links-fixture", "Remote links", map[string]any{"model": "test-model"}); err != nil {
			log.Fatal(err)
		}
		payload := map[string]any{
			"content_blocks": []any{
				map[string]any{"type": "resource_link", "uri": "https://resource.example.invalid/report?q=beta", "title": "Native resource β", "description": "Stored resource metadata", "mimeType": "text/plain", "size": 42},
				map[string]any{"type": "resource_link", "uri": "javascript:alert(1)", "title": "Unsafe resource"},
			},
			"link_previews": []any{
				map[string]any{"url": "http://preview.example.invalid/article", "title": "Native preview β", "description": "Stored preview metadata", "image": "https://tracker.example.invalid/pixel.png"},
				map[string]any{"url": "data:text/html,unsafe", "title": "Unsafe preview"},
			},
		}
		if err := s.AddMessage(context.Background(), "links-message", "links-fixture", "assistant", "Native remote-link proof remains authored text.", payload); err != nil {
			log.Fatal(err)
		}
	}
	if os.Getenv("GI_UX_RECOVERY_CONTROLS") != "" {
		var fixtures []struct {
			ID     string         `json:"id"`
			Fields map[string]any `json:"fields"`
		}
		raw, err := os.ReadFile("tests/ux/fixtures/recovery-controls.json")
		if err != nil {
			log.Fatal(err)
		}
		if err := json.Unmarshal(raw, &fixtures); err != nil {
			log.Fatal(err)
		}
		ctx := context.Background()
		const sessionID = "recovery-controls-fixture"
		if _, err := s.CreateSession(ctx, sessionID, "Recovery control display", map[string]any{"model": "test-model"}); err != nil {
			log.Fatal(err)
		}
		for _, fixture := range fixtures {
			blocks := []any{}
			if fixture.Fields != nil {
				block := map[string]any{"type": "control_intent", "intent": "protected_recovery_continuation", "schema_version": 1, "source_message_id": "source", "source_row_id": 1, "thread_id": 1}
				for key, value := range fixture.Fields {
					block[key] = value
				}
				blocks = append(blocks, block)
			}
			if err := s.AddMessage(ctx, "recovery-control-"+fixture.ID, sessionID, "assistant", "Recovery probe "+fixture.ID+" protected_recovery_continuation Recovery resumed with execution tools", map[string]any{"content_blocks": blocks}); err != nil {
				log.Fatal(err)
			}
		}
	}
	if os.Getenv("GI_UX_RECOVERY_PLACEHOLDERS") != "" {
		var fixtures []struct {
			ID      string `json:"id"`
			Role    string `json:"role"`
			Content string `json:"content"`
			Blocks  []any  `json:"blocks"`
			Media   bool   `json:"media"`
		}
		raw, err := os.ReadFile("tests/ux/fixtures/recovery-placeholders.json")
		if err != nil {
			log.Fatal(err)
		}
		if err := json.Unmarshal(raw, &fixtures); err != nil {
			log.Fatal(err)
		}
		ctx := context.Background()
		const sessionID = "recovery-placeholders-fixture"
		if _, err := s.CreateSession(ctx, sessionID, "Recovery placeholder display", map[string]any{"model": "test-model"}); err != nil {
			log.Fatal(err)
		}
		for _, fixture := range fixtures {
			payload := map[string]any{"content_blocks": fixture.Blocks}
			if fixture.Media {
				media, err := s.CreateMedia(ctx, sessionID, "recovery-retained.txt", "text/plain", []byte("recovery attachment bytes"), nil)
				if err != nil {
					log.Fatal(err)
				}
				payload["media"] = []any{map[string]any{"media_id": media.ID, "session_id": sessionID, "filename": media.Filename, "content_type": media.ContentType}}
			}
			if err := s.AddMessage(ctx, "recovery-placeholder-"+fixture.ID, sessionID, fixture.Role, fixture.Content, payload); err != nil {
				log.Fatal(err)
			}
		}
	}
	if os.Getenv("GI_UX_CARD_REJECTION") != "" {
		var card map[string]any
		raw, err := os.ReadFile("tests/ux/fixtures/card-rejection.json")
		if err != nil {
			log.Fatal(err)
		}
		if err := json.Unmarshal(raw, &card); err != nil {
			log.Fatal(err)
		}
		ctx := context.Background()
		for _, sessionID := range []string{"card-rejection-main", "card-rejection-other"} {
			if _, err := s.CreateSession(ctx, sessionID, sessionID, map[string]any{"model": "test-model"}); err != nil {
				log.Fatal(err)
			}
			if err := s.AddMessage(ctx, sessionID+"-post", sessionID, "assistant", "Native card rejection fixture", map[string]any{"content_blocks": []any{card}}); err != nil {
				log.Fatal(err)
			}
		}
	}
	if os.Getenv("GI_UX_MESSAGE_RETRIEVAL") != "" {
		if err := seedMessageRetrieval(s, gates); err != nil {
			log.Fatal(err)
		}
	}
	if os.Getenv("GI_UX_SPEECH") != "" {
		// Seed valid empty assistant history in this isolated DB. Production
		// HTTP projection and supplied Post rendering still handle the rows.
		if _, err := s.CreateSession(context.Background(), "speech-empty-fixture", "Empty speech fixture", map[string]any{"model": "test-model"}); err != nil {
			log.Fatal(err)
		}
		for i, content := range []string{"", " \n\t "} {
			if err := s.AddMessage(context.Background(), fmt.Sprintf("speech-empty-%d", i), "speech-empty-fixture", "assistant", content, nil); err != nil {
				log.Fatal(err)
			}
		}
	}
	if os.Getenv("GI_UX_COMPACTION") != "" {
		cfg.Compaction = config.CompactionSettings{Enabled: true, ThresholdTokens: 8000, KeepRecentTokens: 10}
		cfg.Hooks.TimeoutMS = 55000
	}
	cfg.Hooks.TimeoutMS = 55000
	engine, err := turn.OpenDurableEngineWithOptions(context.Background(), s, cfg, filepath.Join(dir, "gi.db.durable-turns.sqlite"), durable.Options{
		Models: inference.DurableModel,
		RequestOptions: func(context.Context, durable.ModelRef) (*goai.StreamOptions, error) {
			return &goai.StreamOptions{APIKey: "fixture-only"}, nil
		},
	})
	if err != nil {
		log.Fatal(err)
	}
	defer engine.Close()
	// Hold a real terminal-state hook before claim cleanup. Admission/SSE/store
	// remain production paths; the file gate controls only hook completion.
	var heldCompletion sync.Map
	_, err = engine.RegisterHook(turn.HookSessionState, "ux-completion-admission", func(ctx context.Context, req turn.HookRequest) (turn.HookResponse, error) {
		if req.SessionStatus != "idle" {
			return turn.HookResponse{}, nil
		}
		id, _, claimErr := s.GetSessionActiveTurn(ctx, req.SessionID)
		if claimErr != nil {
			return turn.HookResponse{}, nil
		}
		record, getErr := s.GetTurn(ctx, id)
		if getErr != nil || record.Status != "completed" || !strings.HasPrefix(record.Prompt, "UX completed claim:") {
			return turn.HookResponse{}, nil
		}
		if _, loaded := heldCompletion.LoadOrStore(id, true); loaded {
			return turn.HookResponse{}, nil
		}
		token := strings.TrimSpace(strings.TrimPrefix(record.Prompt, "UX completed claim:"))
		if !regexp.MustCompile(`^[a-zA-Z0-9_-]+$`).MatchString(token) {
			return turn.HookResponse{}, fmt.Errorf("invalid completion token")
		}
		path := filepath.Join(gates, token)
		if err := os.WriteFile(path+".held", []byte(id), 0600); err != nil {
			return turn.HookResponse{}, err
		}
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		for {
			if _, err := os.Stat(path); err == nil {
				return turn.HookResponse{}, nil
			}
			select {
			case <-ctx.Done():
				return turn.HookResponse{}, ctx.Err()
			case <-tick.C:
			}
		}
	})
	if err != nil {
		log.Fatal(err)
	}
	if os.Getenv("GI_UX_COMPACTION") != "" {
		_, err = engine.RegisterHook(turn.HookSessionBeforeCompact, "ux-compaction-gate", func(ctx context.Context, req turn.HookRequest) (turn.HookResponse, error) {
			// Real hook gate; no synthetic lifecycle events or database seeding.
			if req.Payload["reason"] == "manual" {
				tick := time.NewTicker(20 * time.Millisecond)
				defer tick.Stop()
				for {
					if _, err := os.Stat(filepath.Join(gates, "manual-"+req.SessionID)); err == nil {
						break
					}
					select {
					case <-ctx.Done():
						return turn.HookResponse{}, ctx.Err()
					case <-tick.C:
					}
				}
				return turn.HookResponse{Payload: map[string]any{"summary": "Manual summary of decisions and pending work."}}, nil
			}
			last := ""
			if turn, err := s.GetTurn(ctx, req.TurnID); err == nil {
				last = turn.Prompt
			}
			m := regexp.MustCompile(`UX compact (complete|suppress):([a-zA-Z0-9_-]+)`).FindStringSubmatch(last)
			if len(m) > 2 {
				tick := time.NewTicker(20 * time.Millisecond)
				defer tick.Stop()
				for {
					if _, err := os.Stat(filepath.Join(gates, m[2])); err == nil {
						break
					}
					select {
					case <-ctx.Done():
						return turn.HookResponse{}, ctx.Err()
					case <-tick.C:
					}
				}
				if m[1] == "suppress" {
					return turn.HookResponse{Block: true}, nil
				}
			}
			return turn.HookResponse{Payload: map[string]any{"summary": "Preserve user requirements and pending work."}}, nil
		})
		if err != nil {
			log.Fatal(err)
		}
	}
	server := web.New(s, engine, cfg)
	if readyFile := os.Getenv("GI_UX_READY_FILE"); readyFile != "" {
		if err := os.WriteFile(readyFile, []byte(origin), 0600); err != nil {
			log.Fatalf("UX ready file: %v", err)
		}
	}
	var handler http.Handler = server.Handler()
	if os.Getenv("GI_UX_ENDED_STEER") != "" {
		handler = endedSteerFixture(s, handler)
	}
	httpServer := &http.Server{Addr: addr, Handler: handler}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	if err := server.StartWorkspaceIndex(ctx); err != nil {
		log.Fatal(err)
	}
	defer server.CloseWorkspaceIndex()
	if err := httpserver.Run(ctx, stop, 5*time.Second, httpserver.Listener{Server: httpServer, Serve: func() error { return httpServer.Serve(listener) }, Label: "ux"}); err != nil {
		log.Printf("UX HTTP stopped: %v", err)
	}
}
