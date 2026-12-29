package config

import (
	"errors"
	"os"
	"regexp"

	"github.com/haonox/Aegis/internal/auth"
)

type authConfig struct {
	TokenEnv map[string]string `yaml:"token_env"`
}

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func (cfg authConfig) load() (auth.Authenticator, error) {
	tokens := make(map[string]string, len(cfg.TokenEnv))
	for id, name := range cfg.TokenEnv {
		if !envName.MatchString(name) {
			return auth.Authenticator{}, errors.New("auth.token_env: expected an environment variable name")
		}
		token, ok := os.LookupEnv(name)
		if !ok || token == "" {
			return auth.Authenticator{}, errors.New("auth.token_env: referenced variable is unset or empty")
		}
		tokens[id] = token
	}
	return auth.New(tokens)
}
