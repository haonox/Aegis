// Package auth maps static opaque tokens to gateway-controlled identities.
// Authentication does not grant any tool permissions.
package auth

import (
	"crypto/sha256"
	"errors"
	"regexp"

	"github.com/haonox/Aegis/internal/call"
)

const maxTokenBytes = 4096

var (
	principalID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	// RFC 6750 token alphabet, with a local minimum excluding padding.
	tokenFormat = regexp.MustCompile(`^[A-Za-z0-9._~+/-]{32,}=*$`)
)

// Authenticator is immutable after construction. Its zero value rejects all tokens.
type Authenticator struct {
	principals map[[sha256.Size]byte]call.Principal
}

// New takes principal IDs mapped to high-entropy tokens. Only digests and
// identities are retained. No partially valid authenticator is returned.
func New(tokens map[string]string) (Authenticator, error) {
	if len(tokens) == 0 {
		return Authenticator{}, nil
	}
	index := make(map[[sha256.Size]byte]call.Principal, len(tokens))
	for id, token := range tokens {
		if !principalID.MatchString(id) {
			return Authenticator{}, errors.New("auth: invalid principal ID")
		}
		if len(token) > maxTokenBytes || !tokenFormat.MatchString(token) {
			return Authenticator{}, errors.New("auth: invalid bearer token format or length")
		}
		key := digest(token)
		if _, exists := index[key]; exists {
			return Authenticator{}, errors.New("auth: duplicate bearer token")
		}
		index[key] = call.Principal{ID: id}
	}
	return Authenticator{principals: index}, nil
}

func (a Authenticator) Len() int { return len(a.principals) }

// Authenticate requires an exact match. Only validated tokens can enter the
// index, so the request path does not need to reparse the token alphabet.
func (a Authenticator) Authenticate(token string) (call.Principal, error) {
	if len(token) == 0 || len(token) > maxTokenBytes {
		return call.Principal{}, call.Unauthenticated
	}
	principal, ok := a.principals[digest(token)]
	if !ok {
		return call.Principal{}, call.Unauthenticated
	}
	return principal, nil
}

func digest(token string) [sha256.Size]byte {
	// A 32-byte token in hex fits on the stack. append grows for longer
	// credentials, so the digest always covers the entire token.
	var buf [64]byte
	return sha256.Sum256(append(buf[:0], token...))
}
