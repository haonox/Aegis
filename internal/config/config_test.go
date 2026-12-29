package config

import (
	"errors"
	"io/fs"
	"log/slog"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestExampleMatchesDefaults(t *testing.T) {
	want, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if want.Server.Listen != "127.0.0.1:8080" {
		t.Fatal("default listener must stay on loopback")
	}
	got, err := Load("../../configs/aegis.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("example = %+v, defaults = %+v", got, want)
	}
}

func TestMissingFile(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "missing.yaml"))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("expected missing file error, got %v", err)
	}
}

func TestPartialConfig(t *testing.T) {
	cfg, err := decode(strings.NewReader(`
server:
  listen: "[::1]:9090"
  write_timeout: 800ms
log:
  level: warn
  format: text
`))
	if err != nil {
		t.Fatal(err)
	}
	want := defaults()
	want.Server.Listen = "[::1]:9090"
	want.Server.WriteTimeout = 800 * time.Millisecond
	want.Log = Log{Level: slog.LevelWarn, Format: "text"}
	if !reflect.DeepEqual(cfg, want) {
		t.Fatalf("got %+v, want %+v", cfg, want)
	}
}

func TestInvalidConfig(t *testing.T) {
	for _, input := range []string{
		"", "null", "server: [", "{}\n---\n{}", "{}\n---\n[",
		"unknown: true", "server: {addr: '127.0.0.1:8080'}",
		"log: {level: info, level: warn}",
		"server: {listen: ':8080'}", "server: {listen: '127.0.0.1:0'}",
		"server: {listen: '127.0.0.1:65536'}",
		"server: {read_header_timeout: 0s}", "server: {write_timeout: -1s}",
		"server: {idle_timeout: 0s}", "server: {shutdown_timeout: 0s}",
		"server: {shutdown_timeout: 10}",
		"log: {level: invalid}", "log: {level: info+1}", "log: {format: xml}",
		"tools: [null]", "tools: [{name: read}]",
		"tools: [{name: read, target: https://example.com, enabled: true}]",
		"tools: [{name: read, target: https://example.com, parameters: {id: {type: string, typo: true}}}]",
		"tools: [{name: read, target: https://example.com, parameters: {id: {type: object}}}]",
		"tools: [{name: read, target: https://example.com}, {name: read, target: https://other.example.com}]",
	} {
		t.Run(input, func(t *testing.T) {
			if _, err := decode(strings.NewReader(input)); err == nil {
				t.Fatalf("accepted invalid config %q", input)
			}
		})
	}
}
