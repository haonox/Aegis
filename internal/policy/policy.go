// Package policy evaluates static authorization rules on validated tool calls.
package policy

import (
	"fmt"
	"regexp"
	"slices"

	"github.com/haonox/Aegis/internal/call"
	"github.com/haonox/Aegis/internal/registry"
)

// Rule grants or denies a single principal/tool pair. A nonempty set of
// equality tests and an explicit all-arguments match are mutually exclusive.
type Rule struct {
	ID           string         `yaml:"id"`
	Effect       string         `yaml:"effect"`
	Principal    string         `yaml:"principal"`
	Tool         call.ToolName  `yaml:"tool"`
	AllArguments bool           `yaml:"all_arguments"`
	Equals       map[string]any `yaml:"-"`
}

type key struct {
	principal string
	tool      call.ToolName
}

type compiledRule struct {
	id    string
	deny  bool
	tests []condition
}

// Engine is immutable and safe for concurrent use. Its zero value denies all.
type Engine struct {
	version string
	tools   registry.Registry
	index   map[key][]compiledRule
}

var identifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)

// New compiles rules against a specific registry snapshot.
func New(version string, rules []Rule, tools registry.Registry) (Engine, error) {
	if version == "" && len(rules) == 0 {
		return Engine{}, nil
	}
	if !identifier.MatchString(version) {
		return Engine{}, fmt.Errorf("policy: expected a valid version")
	}
	index := make(map[key][]compiledRule)
	seen := make(map[string]bool, len(rules))
	for i, rule := range rules {
		if !identifier.MatchString(rule.ID) || seen[rule.ID] {
			return Engine{}, fmt.Errorf("policy.rules[%d]: invalid or duplicate rule ID", i)
		}
		seen[rule.ID] = true
		if !identifier.MatchString(rule.Principal) || (rule.Effect != "allow" && rule.Effect != "deny") {
			return Engine{}, fmt.Errorf("policy rule %q: invalid principal or effect", rule.ID)
		}
		tool, ok := tools.Lookup(rule.Tool)
		if !ok {
			return Engine{}, fmt.Errorf("policy rule %q: unknown tool", rule.ID)
		}
		if (rule.AllArguments && rule.Equals != nil) || (!rule.AllArguments && len(rule.Equals) == 0) {
			return Engine{}, fmt.Errorf("policy rule %q: specify nonempty equals or all_arguments: true", rule.ID)
		}
		cr := compiledRule{id: rule.ID, deny: rule.Effect == "deny"}
		for name, value := range rule.Equals {
			test, err := compileCondition(tool, name, value)
			if err != nil {
				return Engine{}, fmt.Errorf("policy rule %q: %w", rule.ID, err)
			}
			cr.tests = append(cr.tests, test)
		}
		// Stable evaluation when several predicates fail on one request.
		slices.SortFunc(cr.tests, compareConditions)
		k := key{rule.Principal, rule.Tool}
		index[k] = append(index[k], cr)
	}
	return Engine{version: version, tools: tools, index: index}, nil
}

func (e Engine) Version() string {
	if e.version == "" {
		return "default-deny"
	}
	return e.version
}

// Evaluate returns nil error only for an explicit allow. The first matching
// deny overrides all allows, regardless of their position in the rule list.
func (e Engine) Evaluate(c registry.Resolved) (call.Decision, error) {
	d := call.Decision{Reason: "default_deny", PolicyVersion: e.Version()}
	if c.Target() == "" || (e.index != nil && !e.tools.Owns(c)) {
		d.Reason = "invalid_snapshot"
		return d, call.InternalError
	}
	var allowID string
	for _, rule := range e.index[key{c.Principal().ID, c.ToolName()}] {
		match, err := rule.matches(c)
		if err != nil {
			d.Reason, d.RuleID = "evaluation_error", rule.id
			return d, call.InternalError
		}
		if !match {
			continue
		}
		if rule.deny {
			d.Reason, d.RuleID = "explicit_deny", rule.id
			return d, call.PermissionDenied
		}
		if allowID == "" {
			allowID = rule.id
		}
	}
	if allowID == "" {
		return d, call.PermissionDenied
	}
	d.Allowed, d.Reason, d.RuleID = true, "explicit_allow", allowID
	return d, nil
}
