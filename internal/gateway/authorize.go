// Package gateway coordinates tool governance after authentication.
package gateway

import (
	"github.com/haonox/Aegis/internal/call"
	"github.com/haonox/Aegis/internal/policy"
	"github.com/haonox/Aegis/internal/registry"
)

// Gateway must be built from one validated configuration snapshot.
type Gateway struct {
	Registry registry.Registry
	Policy   policy.Engine
}

// Authorized can only be populated by Authorize. A registry lookup alone
// must never produce a value the executor can use.
type Authorized struct {
	resolved registry.Resolved
}

func (a Authorized) Resolved() registry.Resolved { return a.resolved }

// Authorize exposes the validated target only after an explicit allow. The ID
// and principal come from the authentication adapter, never from the body.
func (g Gateway) Authorize(id string, principal call.Principal, input call.Input) (Authorized, call.Decision, error) {
	bound, err := call.Bind(id, principal, input)
	if err != nil {
		return Authorized{}, call.Decision{}, err
	}
	resolved, err := g.Registry.Resolve(bound)
	if err != nil {
		return Authorized{}, call.Decision{}, err
	}
	decision, err := g.Policy.Evaluate(resolved)
	if err != nil {
		return Authorized{}, decision, err
	}
	if !decision.Allowed {
		return Authorized{}, decision, call.PermissionDenied
	}
	return Authorized{resolved: resolved}, decision, nil
}
