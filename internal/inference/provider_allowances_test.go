package inference

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProviderAllowancePayloads(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		provider, wire string
		windows        int
		used, balance  float64
	}{
		{"anthropic", `{"five_hour":{"utilization":36,"resets_at":"2026-12-01T04:30:00Z"},"seven_day":{"utilization":18,"resets_at":"2026-12-03T00:00:00Z"}}`, 2, 36, 0},
		{"openai", `{"plan_type":"plus","rate_limit":{"allowed":true,"primary_window":{"used_percent":21,"limit_window_seconds":18000,"reset_at":1796098190}}}`, 1, 21, 0},
		{"openai-codex", `{"rate_limit":{"primary_window":{"used_percent":87,"limit_window_seconds":18000,"reset_at":1796098190}}}`, 1, 87, 0},
		{"github-copilot", `{"copilot_plan":"pro","quota_reset_date":"2026-12-30","quota_snapshots":{"premium_interactions":{"remaining":3,"entitlement":5}}}`, 1, 40, 0},
		{"opencode-go", `{"usage":{"rolling":{"status":"ok","percent":12,"resetsAt":"2026-12-01T04:30:00Z"},"weekly":{"status":"ok","percent":10,"resetsAt":"2026-12-03T00:00:00Z"},"monthly":{"status":"ok","percent":5,"resetsAt":"2026-12-31T00:00:00Z"}}}`, 3, 12, 0},
		{"xai", `{"config":{"creditUsagePercent":43,"billingPeriodEnd":"2026-12-30","prepaidBalance":{"val":"1350"}}}`, 1, 43, 13.5},
		{"radius", `{"currency":"USD","balance":{"available":6.75},"current_period":{"actual_charged":1}}`, 0, 0, 6.75},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			var payload map[string]any
			if err := json.Unmarshal([]byte(tc.wire), &payload); err != nil {
				t.Fatal(err)
			}
			u := normalizeAllowance(tc.provider, payload, now)
			if u == nil || !u.CheckedAt.Equal(now) || len(u.Windows) != tc.windows {
				t.Fatalf("usage = %#v", u)
			}
			if tc.windows > 0 && u.Windows[0].UsedPercent != tc.used {
				t.Fatalf("windows = %#v", u.Windows)
			}
			if tc.balance != 0 && (u.Balance == nil || u.Balance.Available != tc.balance) {
				t.Fatalf("balance = %#v", u.Balance)
			}
			if normalizeAllowance(tc.provider, map[string]any{"error": "private raw provider message"}, now) != nil {
				t.Fatal("invalid provider payload should be rejected")
			}
		})
	}
}

func TestProviderAllowanceStoredCredentials(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GI_CODING_AGENT_DIR", dir)
	t.Setenv("PI_CODING_AGENT_DIR", dir)
	t.Setenv("OPENCODE_API_KEY", "fixture-opencode")
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(`{
	  "openai":{"type":"oauth","access":"fixture-codex","accountId":"fixture-account"},
	  "anthropic":{"type":"api_key","key":"not-subscription-oauth"},
	  "github-copilot":{"type":"oauth","access":"inference-only","refresh":"fixture-github"}
	}`), 0600); err != nil {
		t.Fatal(err)
	}
	if c, ok := readAllowanceCredential("openai"); !ok || c.token("openai") != "fixture-codex" || c.AccountID != "fixture-account" {
		t.Fatal("did not load the OAuth account")
	}
	if _, ok := readAllowanceCredential("anthropic"); ok {
		t.Fatal("API key accepted as subscription OAuth")
	}
	if c, ok := readAllowanceCredential("github-copilot"); !ok || c.token("github-copilot") != "fixture-github" {
		t.Fatal("Copilot must use the GitHub OAuth credential, not an inference token")
	}
	if c, ok := readAllowanceCredential("opencode-go"); !ok || c.token("opencode-go") != "fixture-opencode" {
		t.Fatal("did not load the OpenCode Go environment key")
	}
}

type allowanceTransport func(*http.Request) (*http.Response, error)

func (f allowanceTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestProviderAllowanceCacheAndCredentialIdentity(t *testing.T) {
	service := NewProviderAllowanceService()
	credential := allowanceCredential{authEntry: authEntry{Access: "fixture-one"}, AccountID: "fixture-account"}
	service.credential = func(string) (allowanceCredential, bool) { return credential, credential.Access != "" }
	var requests int
	service.client.Transport = allowanceTransport(func(req *http.Request) (*http.Response, error) {
		requests++
		if req.Method != "GET" || req.URL.String() != "https://chatgpt.com/backend-api/wham/usage" || req.Header.Get("Authorization") != "Bearer "+credential.Access || req.Header.Get("ChatGPT-Account-Id") != "fixture-account" {
			t.Fatalf("unexpected provider request: %s %s", req.Method, req.URL)
		}
		if credential.Access == "fixture-two" {
			return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"3600"}}, Body: io.NopCloser(strings.NewReader("fixture raw secret"))}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"rate_limit":{"primary_window":{"used_percent":42}}}`))}, nil
	})
	ctx := context.Background()
	if got := service.Read(ctx, "openai", false); len(got) != 1 || got[0].Usage == nil {
		t.Fatalf("initial accounts = %#v", got)
	}
	service.Read(ctx, "openai", true)
	if requests != 1 {
		t.Fatalf("manual immediately after refresh made %d requests", requests)
	}
	credential.Access = "fixture-two"
	got := service.Read(ctx, "openai", false)
	if len(got) != 1 || got[0].Usage != nil || got[0].Stale || got[0].Error == nil || strings.Contains(*got[0].Error, "secret") {
		t.Fatalf("rotated error should not show old account: %#v", got)
	}
	service.Read(ctx, "openai", true)
	if requests != 2 {
		t.Fatalf("Retry-After not respected: got %d requests", requests)
	}
	credential.Access = ""
	if got := service.Read(ctx, "openai", false); len(got) != 0 {
		t.Fatalf("logged-out account still visible: %#v", got)
	}
}

func TestProviderAllowanceBlocksRedirectsAndInvalidHosts(t *testing.T) {
	for _, host := range []string{"localhost", "http://org.ghe.com", "org.ghe.com/path", "a.b.ghe.com", "evil.net#org.ghe.com"} {
		if _, err := copilotAllowanceEndpoint(host); err == nil {
			t.Fatalf("accepted %q", host)
		}
	}
	if dst, err := copilotAllowanceEndpoint("org.ghe.com"); err != nil || dst != "https://api.org.ghe.com/copilot_internal/user" {
		t.Fatalf("enterprise endpoint = %q, %v", dst, err)
	}
	s := NewProviderAllowanceService()
	calls := 0
	s.client.Transport = allowanceTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://example.invalid/leak"}}, Body: http.NoBody}, nil
	})
	usage, _, err := s.fetch(context.Background(), "anthropic", allowanceCredential{authEntry: authEntry{Access: "fixture-only"}})
	if usage != nil || err == nil || calls != 1 {
		t.Fatalf("unexpected redirect result: %#v, %v, %d calls", usage, err, calls)
	}
}
