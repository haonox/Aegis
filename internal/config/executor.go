package config

import (
	"errors"
	"math"
	"os"
	"regexp"
	"time"

	"github.com/haonox/Aegis/internal/auth"
	"github.com/haonox/Aegis/internal/call"
	"github.com/haonox/Aegis/internal/registry"
)

// Executor holds fixed, per-tool upstream credentials for this configuration.
type Executor struct {
	Timeout          time.Duration            `yaml:"timeout"`
	MaxResponseBytes int64                    `yaml:"max_response_bytes"`
	TokenEnv         map[call.ToolName]string `yaml:"token_env"`
	tokens           map[call.ToolName]string
}

// Keep credentials out of diagnostics, including formatted parent configs.
func (Executor) String() string     { return "executor configuration (redacted)" }
func (e Executor) GoString() string { return e.String() }

func (e Executor) Token(tool call.ToolName) string { return e.tokens[tool] }

var upstreamToken = regexp.MustCompile(`^[A-Za-z0-9._~+/-]+=*$`)

func (e *Executor) load(tools registry.Registry, callers auth.Authenticator) error {
	if e.Timeout <= 0 {
		return errors.New("executor.timeout must be positive")
	}
	// The executor reads one extra byte to detect an oversized stream.
	if e.MaxResponseBytes <= 0 || e.MaxResponseBytes == math.MaxInt64 {
		return errors.New("invalid executor.max_response_bytes")
	}
	for name, variable := range e.TokenEnv {
		if _, ok := tools.Lookup(name); !ok {
			return errors.New("executor.token_env: unknown tool")
		}
		if !envName.MatchString(variable) {
			return errors.New("executor.token_env: expected an environment variable name")
		}
		token := os.Getenv(variable)
		if !upstreamToken.MatchString(token) {
			return errors.New("executor.token_env: missing or invalid bearer token")
		}
		if _, err := callers.Authenticate(token); err == nil {
			return errors.New("executor.token_env: cannot reuse caller credentials")
		}
		if e.tokens == nil {
			e.tokens = make(map[call.ToolName]string)
		}
		e.tokens[name] = token
	}
	return nil
}
