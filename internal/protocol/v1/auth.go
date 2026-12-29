package v1

import (
	"net/http"
	"strings"

	"github.com/haonox/Aegis/internal/auth"
	"github.com/haonox/Aegis/internal/call"
)

// Authenticate checks only the header and removes the credential from the
// request passed to the application. The body is untouched on both paths.
func Authenticate(a auth.Authenticator, r *http.Request) (*http.Request, call.Principal, error) {
	principal, err := a.Authenticate(bearer(r.Header))
	if err != nil {
		return nil, call.Principal{}, call.Unauthenticated
	}
	clean := r.WithContext(r.Context())
	clean.Header = r.Header.Clone()
	clean.Header.Del("Authorization")
	return clean, principal, nil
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
