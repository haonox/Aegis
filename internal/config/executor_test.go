package config

import (
	"fmt"
	"strings"
	"testing"
)

const executorYAML = `
auth:
  token_env: {support: AEGIS_TEST_CALLER}
tools:
  - {name: ticket.read, target: "https://tickets.example.com/read"}
  - {name: ticket.delete, target: "https://tickets.example.com/delete"}
executor:
  token_env:
    ticket.read: AEGIS_TEST_UPSTREAM
`

func TestExecutorCredentials(t *testing.T) {
	const secret = "private-upstream-token"
	t.Setenv("AEGIS_TEST_CALLER", strings.Repeat("a", 32))
	t.Setenv("AEGIS_TEST_UPSTREAM", secret)
	cfg, err := decode(strings.NewReader(executorYAML))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("AEGIS_TEST_UPSTREAM", "changed")
	if cfg.Executor.Token("ticket.read") != secret || cfg.Executor.Token("ticket.delete") != "" {
		t.Fatal("expected credentials bound to one tool at startup")
	}
	if strings.Contains(fmt.Sprintf("%+v %#v", cfg, cfg), secret) {
		t.Fatal("upstream secret exposed in diagnostics")
	}
}

func TestInvalidExecutorConfig(t *testing.T) {
	const token = "test-caller-0123456789-abcdefghijklmnopqrstuvwxyz"
	t.Setenv("AEGIS_TEST_CALLER", token)
	t.Setenv("AEGIS_TEST_UPSTREAM", token)
	t.Setenv("AEGIS_TEST_EMPTY", "")
	t.Setenv("AEGIS_TEST_BAD", "not\na-token")
	for _, y := range []string{
		executorYAML,
		strings.Replace(executorYAML, "ticket.read:", "ticket.unknown:", 1),
		strings.Replace(executorYAML, "AEGIS_TEST_UPSTREAM", "invalid name", 1),
		strings.Replace(executorYAML, "AEGIS_TEST_UPSTREAM", "AEGIS_TEST_BAD", 1),
		strings.Replace(executorYAML, "AEGIS_TEST_UPSTREAM", "AEGIS_TEST_EMPTY", 1),
		"executor: {timeout: 0s}",
		"executor: {timeout: -1s}",
		"executor: {max_response_bytes: 0}",
		"executor: {max_response_bytes: 9223372036854775807}",
		"server: {max_request_bytes: -1}",
		"server: {read_timeout: 0s}",
	} {
		cfg, err := decode(strings.NewReader(y))
		if err == nil || cfg.Registry.Len() != 0 || strings.Contains(err.Error(), token) {
			t.Fatal("configuration accepted, partially loaded or exposed a token")
		}
	}
}
