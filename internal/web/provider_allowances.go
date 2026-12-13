package web

import "net/http"

// Subscription data belongs to the browser owner, not to an unauthenticated
// loopback visitor, a script bearer, or a token passed in the URL.
func (s *Server) handleSubscriptionAllowances(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Add("Vary", "Cookie")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	token, ok := browserOwnerCookie(w, r)
	if !ok {
		return
	}
	if _, err := s.auth.BrowserSessionProof(token); err != nil {
		writeBrowserProofError(w, err)
		return
	}
	accounts := s.allowances.Read(r.Context(), r.URL.Query().Get("provider"), r.URL.Query().Get("refresh") == "1")
	if r.Context().Err() != nil {
		return
	}
	// Reject a request whose owner signed out while an upstream quote was in flight.
	if _, err := s.auth.BrowserSessionProof(token); err != nil {
		writeBrowserProofError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"accounts": accounts})
}
