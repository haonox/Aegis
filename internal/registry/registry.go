// Package registry compiles trusted tool definitions into a read-only catalog.
// Resolving a call does not authorize it or contact the upstream.
package registry

import (
	"fmt"
	"maps"

	"github.com/haonox/Aegis/internal/call"
)

// Definition is a startup configuration entry. Target is a fixed HTTP POST URL.
type Definition struct {
	Name       call.ToolName        `yaml:"name"`
	Target     string               `yaml:"target"`
	Parameters map[string]Parameter `yaml:"parameters"`
}

type Parameter struct {
	Type     string `yaml:"type"`
	Required bool   `yaml:"required"`
}

// Tool is returned by value. The compiled parameter table stays private.
type Tool struct {
	Name       call.ToolName
	Target     string
	parameters map[string]Parameter
	required   int
}

// Accepts reports whether a policy literal matches a declared parameter type.
func (t Tool) Accepts(name string, value any) bool {
	p, ok := t.parameters[name]
	return ok && p.accepts(value)
}

// Registry is immutable after construction. The zero value has no tools.
type Registry struct {
	tools map[call.ToolName]*Tool
}

// New takes a snapshot of all definitions or fails without a partial registry.
func New(definitions []Definition) (Registry, error) {
	if len(definitions) == 0 {
		return Registry{}, nil
	}
	tools := make(map[call.ToolName]*Tool, len(definitions))
	for i, def := range definitions {
		if !def.Name.Valid() {
			return Registry{}, fmt.Errorf("tools[%d]: invalid tool name", i)
		}
		if _, exists := tools[def.Name]; exists {
			return Registry{}, fmt.Errorf("duplicate tool %q", def.Name)
		}
		tool, err := compile(def)
		if err != nil {
			return Registry{}, fmt.Errorf("tool %q: %w", def.Name, err)
		}
		tools[def.Name] = &tool
	}
	return Registry{tools: tools}, nil
}

func (r Registry) Len() int { return len(r.tools) }

func (r Registry) Lookup(name call.ToolName) (Tool, bool) {
	tool, ok := r.tools[name]
	if !ok {
		return Tool{}, false
	}
	return *tool, true
}

// Owns prevents using a call resolved against a different registry snapshot.
func (r Registry) Owns(c Resolved) bool {
	return c.tool != nil && r.tools[c.bound.Input.Tool] == c.tool
}

// Resolved holds the validated argument snapshot and the matching fixed target.
type Resolved struct {
	bound call.Call
	tool  *Tool
}

// Call returns an independent copy for policy or execution. Only scalar
// parameter types are supported, so a shallow map clone isolates every value.
func (r Resolved) Call() call.Call {
	c := r.bound
	c.Input.Arguments = maps.Clone(c.Input.Arguments)
	return c
}

func (r Resolved) Target() string {
	if r.tool == nil {
		return ""
	}
	return r.tool.Target
}

func (r Resolved) Principal() call.Principal { return r.bound.Principal }
func (r Resolved) ToolName() call.ToolName   { return r.bound.Input.Tool }

// Argument exposes one immutable scalar without cloning the entire map.
func (r Resolved) Argument(name string) (any, bool) {
	value, ok := r.bound.Input.Arguments[name]
	return value, ok
}

// Resolve requires a bound call. The caller is responsible for authenticating
// the principal before binding it.
func (r Registry) Resolve(c call.Call) (Resolved, error) {
	if err := c.Validate(); err != nil {
		return Resolved{}, err
	}
	tool, ok := r.tools[c.Input.Tool]
	if !ok {
		return Resolved{}, call.ToolNotFound
	}
	if !tool.accepts(c.Input.Arguments) {
		return Resolved{}, call.InvalidArguments
	}
	c.Input.Arguments = maps.Clone(c.Input.Arguments)
	return Resolved{bound: c, tool: tool}, nil
}
