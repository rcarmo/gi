package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProviderAllowanceOwnerGuard(t *testing.T) {
	s := authSessionServer(t)
	// Always use an unsupported provider so the route cannot contact a real account.
	const path = "/agent/subscription-allowances?provider=fixture-unknown"
	owner := loginBrowser(t, s, false)
	for _, tc := range []struct {
		name, method, origin, bearer string
		cookie                       *http.Cookie
		status                       int
	}{
		{"owner", "GET", "", "", owner, 200},
		{"visitor", "GET", "", "", nil, 401},
		{"cross-origin", "GET", "https://elsewhere.invalid", "", owner, 403},
		{"bearer", "GET", "", "Bearer fixture", owner, 403},
		{"method", "POST", "", "", owner, 405},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, "http://localhost"+path, nil)
			r.RemoteAddr = "127.0.0.1:1234"
			if tc.cookie != nil {
				r.AddCookie(tc.cookie)
			}
			if tc.origin != "" {
				r.Header.Set("Origin", tc.origin)
			}
			if tc.bearer != "" {
				r.Header.Set("Authorization", tc.bearer)
			}
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			if w.Code != tc.status || w.Header().Get("Cache-Control") != "private, no-store" {
				t.Fatalf("got status %d and %s", w.Code, w.Body)
			}
			if tc.status == 200 && !strings.Contains(w.Body.String(), `"accounts":[]`) {
				t.Fatalf("missing empty accounts: %s", w.Body)
			}
		})
	}
}
