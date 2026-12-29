package policy

import (
	"encoding/json"
	"fmt"
	"math/big"
	"strconv"
	"strings"

	"github.com/haonox/Aegis/internal/registry"
)

type condition struct {
	name  string
	value any
}

func compareConditions(a, b condition) int { return strings.Compare(a.name, b.name) }

func compileCondition(tool registry.Tool, name string, value any) (condition, error) {
	if !tool.Accepts(name, value) {
		return condition{}, fmt.Errorf("unknown parameter or invalid value for %q", name)
	}
	if n, ok := value.(json.Number); ok {
		rat, valid := decimal(n)
		if !valid {
			return condition{}, fmt.Errorf("number outside policy limits for %q", name)
		}
		value = rat
	}
	return condition{name, value}, nil
}

func (rule compiledRule) matches(c registry.Resolved) (bool, error) {
	for _, test := range rule.tests {
		got, ok := c.Argument(test.name)
		if !ok {
			return false, nil
		}
		if want, numeric := test.value.(*big.Rat); numeric {
			n, ok := got.(json.Number)
			if !ok {
				return false, fmt.Errorf("invalid number type")
			}
			v, valid := decimal(n)
			if !valid {
				return false, fmt.Errorf("number outside policy limits")
			}
			if want.Cmp(v) != 0 {
				return false, nil
			}
		} else if got != test.value {
			return false, nil
		}
	}
	return true, nil
}

// Both operands have already passed the registry's JSON number validation.
// Bound work before expanding exponents, and compare 1, 1.0 and 1e0 exactly.
func decimal(n json.Number) (*big.Rat, bool) {
	s := n.String()
	if len(s) > 256 {
		return nil, false
	}
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		exp, err := strconv.Atoi(s[i+1:])
		if err != nil || exp < -1024 || exp > 1024 {
			return nil, false
		}
	}
	return new(big.Rat).SetString(s)
}
