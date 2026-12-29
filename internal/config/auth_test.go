package config

import (
	"fmt"
	"strings"
	"testing"

	"github.com/haonox/Aegis/internal/call"
)

func TestAuthEnvironmentSnapshot(t *testing.T) {
	const env = "AEGIS_SUPPORT_TOKEN"
	const path = "../../configs/auth.yaml"
	first := strings.Repeat("a", 32)
	second := strings.Repeat("b", 32)
	t.Setenv(env, first)
	before, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(env, second)
	after, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		cfg            Config
		valid, invalid string
	}{{before, first, second}, {after, second, first}} {
		if got, err := tc.cfg.Auth.Authenticate(tc.valid); err != nil || got.ID != "support" {
			t.Fatalf("unexpected principal %+v, err %v", got, err)
		}
		if _, err := tc.cfg.Auth.Authenticate(tc.invalid); err != call.Unauthenticated {
			t.Fatal("token matched outside its snapshot")
		}
		if strings.Contains(fmt.Sprintf("%+v", tc.cfg), tc.valid) {
			t.Fatal("runtime config disclosed plaintext token")
		}
	}
}

func TestInvalidAuthConfig(t *testing.T) {
	secret := strings.Repeat("a", 32)
	t.Setenv("AEGIS_TEST_A", secret)
	t.Setenv("AEGIS_TEST_B", secret)
	t.Setenv("AEGIS_TEST_EMPTY", "")
	t.Setenv("AEGIS_TEST_BAD", secret+"\n")
	for _, input := range []string{
		"token_env: {agent: AEGIS_TEST_EMPTY}",
		"token_env: {agent: AEGIS_TEST_BAD}",
		"token_env: {agent: 'invalid name'}",
		"token_env: {agent: AEGIS_TEST_A, other: AEGIS_TEST_B}",
		"token_env: {agent: AEGIS_TEST_A, agent: AEGIS_TEST_B}",
		"token_env: {agent: null}",
		"tokens: {agent: " + secret + "}",
		"token_env: {agent: " + secret + "}",
	} {
		cfg, err := decode(strings.NewReader("auth:\n  " + input))
		if err == nil || cfg.Auth.Len() != 0 {
			t.Fatal("accepted invalid auth configuration")
		}
		if strings.Contains(err.Error(), secret) {
			t.Fatal("error contained token")
		}
	}
}
