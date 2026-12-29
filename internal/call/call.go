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
	c := Call{RequestID: requestID, Principal: principal, Input: input}
	if err := c.Validate(); err != nil {
		return Call{}, err
	}
	return c, nil
}

// Validate checks the structural invariants of a bound call.
func (c Call) Validate() error {
	if strings.TrimSpace(c.RequestID) == "" {
		return InternalError
	}
	if strings.TrimSpace(c.Principal.ID) == "" {
		return Unauthenticated
	}
	if !c.Input.Tool.Valid() || c.Input.Arguments == nil {
		return InvalidRequest
	}
	return nil
}

// Decision is an internal policy outcome. The zero value denies execution.
// RuleID, Reason and PolicyVersion are internal audit data.
type Decision struct {
	Allowed       bool
	RuleID        string
	Reason        string
	PolicyVersion string
}

// Result represents a completed execution. A nil value is a successful null.
type Result struct {
	RequestID string
	Value     any
}
