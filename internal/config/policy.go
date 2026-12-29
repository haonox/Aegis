package config

import (
	"encoding/json"
	"fmt"

	"go.yaml.in/yaml/v3"

	"github.com/haonox/Aegis/internal/policy"
	"github.com/haonox/Aegis/internal/registry"
)

type policyConfig struct {
	Version string        `yaml:"version"`
	Rules   []*ruleConfig `yaml:"rules"`
}

type ruleConfig struct {
	policy.Rule `yaml:",inline"`
	Conditions  map[string]yaml.Node `yaml:"equals"`
}

func (cfg policyConfig) load(auth authConfig, tools registry.Registry) (policy.Engine, error) {
	rules := make([]policy.Rule, len(cfg.Rules))
	for i, raw := range cfg.Rules {
		if raw == nil {
			return policy.Engine{}, fmt.Errorf("policy.rules[%d]: expected a rule", i)
		}
		rule := raw.Rule
		if _, ok := auth.TokenEnv[rule.Principal]; !ok {
			return policy.Engine{}, fmt.Errorf("policy.rules[%d]: unknown principal", i)
		}
		if raw.Conditions != nil {
			rule.Equals = make(map[string]any, len(raw.Conditions))
		}
		for name, node := range raw.Conditions {
			if node.Kind != yaml.ScalarNode {
				return policy.Engine{}, fmt.Errorf("policy.rules[%d]: expected a scalar for %q", i, name)
			}
			// Preserve the original decimal digits instead of decoding as float64.
			switch node.ShortTag() {
			case "!!str":
				rule.Equals[name] = node.Value
			case "!!bool":
				var value bool
				if err := node.Decode(&value); err != nil {
					return policy.Engine{}, fmt.Errorf("policy.rules[%d]: invalid boolean for %q", i, name)
				}
				rule.Equals[name] = value
			case "!!int", "!!float":
				rule.Equals[name] = json.Number(node.Value)
			default:
				return policy.Engine{}, fmt.Errorf("policy.rules[%d]: expected a scalar for %q", i, name)
			}
		}
		rules[i] = rule
	}
	return policy.New(cfg.Version, rules, tools)
}
