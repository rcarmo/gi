package inference

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	goai "github.com/rcarmo/go-ai"
)

// Account endpoints follow Piclaw's subscription-allowances adapters. Unlike
// model base URLs, these destinations are fixed and do not follow redirects.
var allowanceEndpoints = map[string]string{
	"anthropic":      "https://api.anthropic.com/api/oauth/usage",
	"github-copilot": "https://api.github.com/copilot_internal/user",
	"openai":         "https://chatgpt.com/backend-api/wham/usage",
	"openai-codex":   "https://chatgpt.com/backend-api/wham/usage",
	"opencode-go":    "https://opencode.ai/zen/go/v1/usage",
	"radius":         "https://radius.pi.dev/v1/billing",
	"xai":            "https://cli-chat-proxy.grok.com/v1/billing?format=credits",
}

var allowanceProviders = []string{"anthropic", "github-copilot", "openai", "openai-codex", "opencode-go", "radius", "xai"}

type ProviderAllowance struct {
	Provider string          `json:"provider"`
	Usage    *allowanceUsage `json:"usage"`
	Stale    bool            `json:"stale"`
	Error    *string         `json:"error"`
}

type allowanceCredential struct {
	authEntry
	AccountID string `json:"accountId"`
}

func readAllowanceCredential(provider string) (allowanceCredential, bool) {
	var credential allowanceCredential
	if root, err := openCredentialRoot(false); err == nil {
		defer root.Close()
		if doc, err := readCredentialDocument(root); err == nil {
			if raw, found := doc.entries[provider]; found {
				if json.Unmarshal(raw, &credential) != nil {
					return credential, false
				}
				if provider == "opencode-go" {
					return credential, entryAuthType(credential.authEntry) == "api_key" && credential.token(provider) != ""
				}
				return credential, entryAuthType(credential.authEntry) == "oauth" && credential.token(provider) != ""
			}
		} else {
			// An unreadable credential file must not cause another identity to be used.
			return credential, false
		}
	}
	if provider == "opencode-go" {
		credential.Key = goai.GetEnvAPIKey(goai.Provider(provider))
		return credential, credential.Key != ""
	}
	return credential, false
}

func (c allowanceCredential) token(provider string) string {
	switch provider {
	case "github-copilot":
		return c.Refresh // GitHub OAuth token, not the Copilot inference token.
	case "opencode-go":
		if c.Key != "" {
			return c.Key
		}
		return c.APIKey
	default:
		return c.Access
	}
}

func (c allowanceCredential) key(provider string) [32]byte {
	return sha256.Sum256([]byte(c.token(provider) + "\x00" + c.AccountID + "\x00" + c.EnterpriseURL))
}

type allowanceCache struct {
	key          [32]byte
	account      ProviderAllowance
	next, manual time.Time
}

type ProviderAllowanceService struct {
	client     *http.Client
	credential func(string) (allowanceCredential, bool)
	mu         sync.Mutex
	cache      map[string]allowanceCache
	pending    map[string]chan struct{}
}

func NewProviderAllowanceService() *ProviderAllowanceService {
	return &ProviderAllowanceService{
		client:     &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		credential: readAllowanceCredential,
		cache:      make(map[string]allowanceCache), pending: make(map[string]chan struct{}),
	}
}

// Read uses a bounded set of providers, refreshes them concurrently and drops
// results if the corresponding account was removed or changed during the read.
func (s *ProviderAllowanceService) Read(ctx context.Context, provider string, refresh bool) []ProviderAllowance {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	providers := allowanceProviders
	if provider != "" {
		if _, ok := allowanceEndpoints[provider]; !ok {
			return []ProviderAllowance{}
		}
		providers = []string{provider}
	}
	results := make([]*ProviderAllowance, len(providers))
	var wg sync.WaitGroup
	for i, id := range providers {
		wg.Go(func() { results[i] = s.read(ctx, id, refresh) })
	}
	wg.Wait()
	out := make([]ProviderAllowance, 0, len(results))
	for _, account := range results {
		if account == nil {
			continue
		}
		credential, ok := s.credential(account.Provider)
		s.mu.Lock()
		cached, exists := s.cache[account.Provider]
		s.mu.Unlock()
		if ok && exists && credential.key(account.Provider) == cached.key && cached.account.Usage == account.Usage && cached.account.Error == account.Error {
			out = append(out, *account)
		}
	}
	return out
}

func (s *ProviderAllowanceService) read(ctx context.Context, provider string, refresh bool) *ProviderAllowance {
	for ctx.Err() == nil {
		credential, ok := s.credential(provider)
		s.mu.Lock()
		if !ok {
			delete(s.cache, provider)
			s.mu.Unlock()
			return nil
		}
		key := credential.key(provider)
		cached := s.cache[provider]
		if cached.key != key {
			cached = allowanceCache{}
		}
		if (!refresh && time.Now().Before(cached.next)) || (refresh && time.Now().Before(cached.manual)) {
			s.mu.Unlock()
			return &cached.account
		}
		if wait := s.pending[provider]; wait != nil {
			s.mu.Unlock()
			select {
			case <-wait:
				continue
			case <-ctx.Done():
				return nil
			}
		}
		wait := make(chan struct{})
		s.pending[provider] = wait
		s.mu.Unlock()

		// Match Piclaw's account reads; renew existing OAuth through Gi's native
		// credential flow, not via a second implementation. A Copilot quota
		// read uses the underlying GitHub token instead of exchanging it.
		var lookupError error
		if provider != "opencode-go" && provider != "github-copilot" && credential.Expires > 0 && credential.Expires <= time.Now().UnixMilli() {
			token, err := ProviderToken(ctx, provider)
			fresh, exists := s.credential(provider)
			if err != nil || !exists || fresh.token(provider) != token {
				lookupError = errors.New("Reconnect the provider to check allowances.")
			} else {
				credential = fresh
				key = fresh.key(provider)
				if cached.key != key {
					cached = allowanceCache{}
				}
			}
		}
		account := ProviderAllowance{Provider: provider}
		var retry time.Duration
		if lookupError == nil {
			account.Usage, retry, lookupError = s.fetch(ctx, provider, credential)
		}
		if lookupError != nil {
			message := lookupError.Error()
			account.Error, account.Usage = &message, cached.account.Usage
			account.Stale = account.Usage != nil
		}
		fresh, exists := s.credential(provider)
		current := exists && fresh.key(provider) == key && ctx.Err() == nil
		s.mu.Lock()
		if current {
			now := time.Now()
			cooldown := 15 * time.Second
			if provider == "anthropic" {
				cooldown = time.Minute
			}
			cooldown = max(cooldown, retry)
			next := now.Add(5 * time.Minute)
			if account.Usage != nil {
				for _, window := range account.Usage.Windows {
					if window.ResetsAt != nil && window.ResetsAt.After(now) && window.ResetsAt.Before(next) {
						next = *window.ResetsAt
					}
				}
			}
			s.cache[provider] = allowanceCache{key: key, account: account, next: nextTime(next, now.Add(cooldown)), manual: now.Add(cooldown)}
		}
		delete(s.pending, provider)
		close(wait)
		s.mu.Unlock()
		if current {
			return &account
		}
		return nil
	}
	return nil
}

func nextTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func (s *ProviderAllowanceService) fetch(ctx context.Context, provider string, credential allowanceCredential) (*allowanceUsage, time.Duration, error) {
	destination := allowanceEndpoints[provider]
	if provider == "github-copilot" {
		var err error
		destination, err = copilotAllowanceEndpoint(credential.EnterpriseURL)
		if err != nil {
			return nil, 0, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, destination, nil)
	if err != nil {
		return nil, 0, errors.New("Allowances are unavailable.")
	}
	token, err := validProviderToken(credential.token(provider))
	if err != nil {
		return nil, 0, errors.New("Reconnect the provider to check allowances.")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	switch provider {
	case "anthropic":
		req.Header.Set("anthropic-beta", "oauth-2025-04-20")
	case "openai", "openai-codex":
		id := credential.AccountID
		if id == "" {
			id = codexAllowanceAccount(token)
		}
		if id != "" {
			req.Header.Set("ChatGPT-Account-Id", id)
		}
	case "github-copilot":
		req.Header.Set("Authorization", "token "+token)
		req.Header.Set("Editor-Version", "vscode/1.96.2")
		req.Header.Set("Editor-Plugin-Version", "copilot-chat/0.26.7")
		req.Header.Set("X-Github-Api-Version", "2025-04-01")
	case "xai":
		req.Header.Set("X-XAI-Token-Auth", "xai-grok-cli")
	}
	response, err := s.client.Do(req)
	if err != nil {
		return nil, 0, errors.New("Could not reach the provider to check allowances.")
	}
	defer response.Body.Close()
	if response.StatusCode == 401 {
		return nil, 0, errors.New("Provider rejected the credentials. Reconnect to check allowances.")
	}
	if response.StatusCode != 200 {
		return nil, allowanceRetryAfter(response.Header.Get("Retry-After")), fmt.Errorf("Provider allowances unavailable (HTTP %d).", response.StatusCode)
	}
	const maxBody = 256 << 10
	body, err := io.ReadAll(io.LimitReader(response.Body, maxBody+1))
	if err != nil || len(body) > maxBody {
		return nil, 0, errors.New("Could not read the provider allowance response.")
	}
	var payload map[string]any
	if json.Unmarshal(body, &payload) != nil || payload == nil {
		return nil, 0, errors.New("Provider returned an invalid allowance response.")
	}
	usage := normalizeAllowance(provider, payload, time.Now().UTC())
	if usage == nil {
		return nil, 0, errors.New("Provider returned an unrecognized allowance response.")
	}
	return usage, 0, nil
}

func allowanceRetryAfter(raw string) time.Duration {
	raw = strings.TrimSpace(raw)
	if sec, err := strconv.ParseUint(raw, 10, 64); err == nil {
		return time.Duration(min(sec, 7*86400)) * time.Second
	}
	if at, err := http.ParseTime(raw); err == nil {
		return min(max(time.Until(at), 0), 7*24*time.Hour)
	}
	return 0
}

func codexAllowanceAccount(token string) string {
	parts := strings.SplitN(token, ".", 4)
	if len(parts) != 3 || len(parts[1]) > 32768 {
		return ""
	}
	data, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var claims struct {
		Auth struct {
			ID string `json:"chatgpt_account_id"`
		} `json:"https://api.openai.com/auth"`
	}
	if json.Unmarshal(data, &claims) != nil {
		return ""
	}
	return claims.Auth.ID
}

var copilotAllowanceHost = regexp.MustCompile(`^(api\.)?[a-z0-9]([a-z0-9-]*[a-z0-9])?\.ghe\.com$`)

func copilotAllowanceEndpoint(enterprise string) (string, error) {
	enterprise = strings.TrimSpace(enterprise)
	if enterprise == "" {
		return allowanceEndpoints["github-copilot"], nil
	}
	if !strings.Contains(enterprise, "://") {
		enterprise = "https://" + enterprise
	}
	u, err := url.Parse(enterprise)
	invalid := errors.New("GitHub Copilot enterprise host is unsupported. Reconnect GitHub Copilot.")
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return "", invalid
	}
	host := strings.ToLower(u.Hostname())
	if host == "github.com" || host == "api.github.com" {
		return allowanceEndpoints["github-copilot"], nil
	}
	if !copilotAllowanceHost.MatchString(host) {
		return "", invalid
	}
	if !strings.HasPrefix(host, "api.") {
		host = "api." + host
	}
	return "https://" + host + "/copilot_internal/user", nil
}
