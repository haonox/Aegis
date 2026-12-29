package v1

import (
	"crypto/rand"
	"net/http"
	"strings"

	"github.com/haonox/Aegis/internal/auth"
	"github.com/haonox/Aegis/internal/call"
)

// AuthenticatedHandler receives a gateway request ID and verified principal.
// A later policy decision is still required before any tool execution.
type AuthenticatedHandler func(http.ResponseWriter, *http.Request, string, call.Principal)

// RequireAuth verifies credentials before reading the body or resolving a tool.
func RequireAuth(a auth.Authenticator, next AuthenticatedHandler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := rand.Text()
		principal, err := a.Authenticate(bearer(r.Header))
		if err != nil {
			failure, encodeErr := EncodeFailure(id, call.Unauthenticated)
			if encodeErr != nil {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", MediaType)
			w.Header().Set("WWW-Authenticate", `Bearer realm="aegis"`)
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(failure.Status)
			w.Write(failure.Body)
			return
		}
		// Isolate downstream code from the credential and preserve the
		// caller's original request for other HTTP middleware.
		clean := r.WithContext(r.Context())
		clean.Header = r.Header.Clone()
		clean.Header.Del("Authorization")
		next(w, clean, id, principal)
	})
}

func bearer(h http.Header) string {
	values := h.Values("Authorization")
	if len(values) != 1 {
		return ""
	}
	scheme, token, ok := strings.Cut(values[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	// A token containing separators or whitespace cannot match the index.
	return strings.TrimLeft(token, " ")
}
