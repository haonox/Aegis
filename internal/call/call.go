// Package call defines the transport-independent data used by tool governance.
package call

import (
	"regexp"
	"strings"
)

// ToolName is the exact registry key, never a URL or a path.
type ToolName string

var namePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)*$`)

func (n ToolName) Valid() bool {
	return len(n) <= 128 && namePattern.MatchString(string(n))
}

// Input is the entire set of fields controlled by the caller. Arguments are
// untrusted until validated against the registered tool's definition.
type Input struct {
	Tool      ToolName
	Arguments map[string]any
}

// Principal comes from verified credentials, never from Input.
type Principal struct {
	ID string
}

// Call binds input to the identity and request ID supplied by the gateway.
// Once validated, its argument tree must be treated as read-only.
type Call struct {
	RequestID string
	Principal Principal
	Input     Input
}

// Bind checks completeness, not authentication or authorization.
func Bind(requestID string, principal Principal, input Input) (Call, error) {
	if strings.TrimSpace(requestID) == "" {
		return Call{}, InternalError
	}
	if strings.TrimSpace(principal.ID) == "" {
		return Call{}, Unauthenticated
	}
	if !input.Tool.Valid() || input.Arguments == nil {
		return Call{}, InvalidRequest
	}
	return Call{RequestID: requestID, Principal: principal, Input: input}, nil
}

// Decision is an internal policy outcome. The zero value denies execution.
// Reason and PolicyVersion are for audit, not for public error messages.
type Decision struct {
	Allowed       bool
	Reason        string
	PolicyVersion string
}

// Result represents a completed execution. A nil value is a successful null.
type Result struct {
	RequestID string
	Value     any
}
