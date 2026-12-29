package registry

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"strconv"
	"strings"
)

func compile(def Definition) (Tool, error) {
	if !validTarget(def.Target) {
		// Do not echo a rejected URL that might contain credentials.
		return Tool{}, errors.New("target must be an absolute HTTP(S) URL without credentials, query or fragment")
	}
	tool := Tool{Name: def.Name, Target: def.Target, parameters: maps.Clone(def.Parameters)}
	for name, param := range tool.parameters {
		if name == "" || strings.TrimSpace(name) != name {
			return Tool{}, errors.New("invalid parameter name")
		}
		switch param.Type {
		case "string", "boolean", "number":
		default:
			return Tool{}, fmt.Errorf("parameter %q: expected type string, boolean or number", name)
		}
		if param.Required {
			tool.required++
		}
	}
	return tool, nil
}

func validTarget(target string) bool {
	if strings.ContainsAny(target, "?#{}\\ \t\r\n") {
		return false
	}
	u, err := url.Parse(target)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") ||
		u.Hostname() == "" || u.User != nil || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return false
		}
	}
	return true
}

func (t Tool) accepts(args map[string]any) bool {
	if len(args) < t.required || len(args) > len(t.parameters) {
		return false
	}
	missing := t.required
	for name, value := range args {
		param, ok := t.parameters[name]
		if !ok || !param.accepts(value) {
			return false
		}
		if param.Required {
			missing--
		}
	}
	return missing == 0
}

func (p Parameter) accepts(value any) bool {
	switch v := value.(type) {
	case string:
		return p.Type == "string" && strings.TrimSpace(v) != ""
	case bool:
		return p.Type == "boolean"
	case json.Number:
		// Validate even when a non-HTTP adapter constructed the number.
		if p.Type != "number" || v == "" {
			return false
		}
		_, err := json.Marshal(v)
		return err == nil
	default:
		return false
	}
}
