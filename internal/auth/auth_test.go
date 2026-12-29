package auth_test

import (
	"strings"
	"sync"
	"testing"

	"github.com/haonox/Aegis/internal/auth"
	"github.com/haonox/Aegis/internal/call"
)

const sampleToken = "test-only.ABC0123456789-abcdef_0123456789~+/=="

func TestAuthenticator(t *testing.T) {
	other := strings.Repeat("c", 4096)
	input := map[string]string{"support": sampleToken, "service_2": other}
	a, err := auth.New(input)
	if err != nil || a.Len() != 2 {
		t.Fatalf("failed to build authenticator: %v", err)
	}
	input["support"] = "changed"
	for token, id := range map[string]string{sampleToken: "support", other: "service_2"} {
		p, err := a.Authenticate(token)
		if err != nil || p.ID != id {
			t.Fatalf("expected %s, got %+v, %v", id, p, err)
		}
	}
	for _, token := range []string{"", "changed", strings.ToLower(sampleToken), strings.TrimRight(sampleToken, "="), " " + sampleToken, other[:64], other[:4095] + "d", other + "a"} {
		assertDenied(t, a, token)
	}
}

func assertDenied(t *testing.T, a auth.Authenticator, token string) {
	t.Helper()
	if p, err := a.Authenticate(token); err != call.Unauthenticated || p != (call.Principal{}) {
		t.Fatalf("unexpected authentication result: %+v, %v", p, err)
	}
}

func TestDenyByDefault(t *testing.T) {
	var zero auth.Authenticator
	assertDenied(t, zero, sampleToken)
	empty, err := auth.New(nil)
	if err != nil || empty.Len() != 0 {
		t.Fatal("expected an empty authenticator")
	}
	assertDenied(t, empty, sampleToken)
}

func TestInvalidConfiguration(t *testing.T) {
	for _, bad := range []map[string]string{
		{"": sampleToken}, {" agent": sampleToken}, {strings.Repeat("a", 129): sampleToken},
		{"agent": ""}, {"agent": strings.Repeat("x", 31) + "=="}, {"agent": strings.Repeat("x", 4097)},
		{"agent": sampleToken + "\n"}, {"agent": sampleToken + "suffix"}, {"agent": strings.Repeat("a", 32) + ";"},
		{"a": sampleToken, "b": sampleToken},
	} {
		a, err := auth.New(bad)
		if err == nil || a.Len() != 0 || strings.Contains(err.Error(), sampleToken) {
			t.Fatalf("invalid configuration was accepted or disclosed credentials")
		}
		assertDenied(t, a, sampleToken)
	}
}

func TestConcurrentAuthentication(t *testing.T) {
	a, err := auth.New(map[string]string{"support": sampleToken})
	if err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	for range 16 {
		group.Go(func() {
			for range 100 {
				if p, err := a.Authenticate(sampleToken); err != nil || p.ID != "support" {
					t.Error("valid token rejected")
					return
				}
				if _, err := a.Authenticate("unknown"); err != call.Unauthenticated {
					t.Error("unknown token accepted")
					return
				}
			}
		})
	}
	group.Wait()
}

func BenchmarkAuthenticate(b *testing.B) {
	a, err := auth.New(map[string]string{"support": sampleToken})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := a.Authenticate(sampleToken); err != nil {
			b.Fatal(err)
		}
	}
}
