package main

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/haonox/Aegis/internal/config"
)

func TestLogger(t *testing.T) {
	var out bytes.Buffer
	logger := newLogger(&out, config.Log{Level: slog.LevelWarn, Format: "json"})
	logger.Info("filtered")
	logger.Warn("test warning")
	var record map[string]string
	if err := json.Unmarshal(out.Bytes(), &record); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"service": "aegis", "version": version, "level": "WARN", "msg": "test warning",
	} {
		if record[key] != want {
			t.Errorf("%s = %q, want %q", key, record[key], want)
		}
	}

	out.Reset()
	newLogger(&out, config.Log{Level: slog.LevelDebug, Format: "text"}).Debug("test")
	if !strings.Contains(out.String(), "level=DEBUG msg=test") {
		t.Fatalf("unexpected text log %q", out.String())
	}
}

func TestCLI(t *testing.T) {
	for _, tc := range []struct {
		args   []string
		code   int
		stdout string
		stderr string
	}{
		{[]string{"-version"}, 0, "aegis " + version + "\n", ""},
		{[]string{"-check-config"}, 0, "configuration valid\n", ""},
		{[]string{"-check-config", "-config", "../../configs/aegis.yaml"}, 0, "configuration valid\n", ""},
		{[]string{"-config", "missing.yaml", "-check-config"}, 1, "", "missing.yaml"},
		{[]string{"-help"}, 0, "", "Usage of aegis"},
		{[]string{"-unknown"}, 2, "", "Usage of aegis"},
		{[]string{"extra"}, 2, "", "Usage of aegis"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := execute(tc.args, &stdout, &stderr)
			if code != tc.code || stdout.String() != tc.stdout || !strings.Contains(stderr.String(), tc.stderr) {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
			}
		})
	}
}
