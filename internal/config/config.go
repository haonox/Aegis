// Package config loads and validates the gateway's startup configuration.
package config

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"os"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/haonox/Aegis/internal/auth"
	"github.com/haonox/Aegis/internal/policy"
	"github.com/haonox/Aegis/internal/registry"
)

type Config struct {
	Server   Server             `yaml:"server"`
	Executor Executor           `yaml:"executor"`
	Log      Log                `yaml:"log"`
	Registry registry.Registry  `yaml:"-"`
	Auth     auth.Authenticator `yaml:"-"`
	Policy   policy.Engine      `yaml:"-"`
}

type Server struct {
	Listen            string        `yaml:"listen"`
	ReadHeaderTimeout time.Duration `yaml:"read_header_timeout"`
	ReadTimeout       time.Duration `yaml:"read_timeout"`
	MaxRequestBytes   int64         `yaml:"max_request_bytes"`
	WriteTimeout      time.Duration `yaml:"write_timeout"`
	IdleTimeout       time.Duration `yaml:"idle_timeout"`
	ShutdownTimeout   time.Duration `yaml:"shutdown_timeout"`
}

type Log struct {
	Level  slog.Level `yaml:"level"`
	Format string     `yaml:"format"`
}

func defaults() Config {
	return Config{
		Server: Server{
			Listen:            "127.0.0.1:8080",
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       5 * time.Second,
			MaxRequestBytes:   1 << 20,
			WriteTimeout:      15 * time.Second,
			IdleTimeout:       time.Minute,
			ShutdownTimeout:   10 * time.Second,
		},
		Executor: Executor{Timeout: 5 * time.Second, MaxResponseBytes: 1 << 20},
		Log:      Log{Level: slog.LevelInfo, Format: "json"},
	}
}

// Load applies a single YAML document over the defaults. An empty path
// selects the built-in defaults without reading the filesystem.
func Load(path string) (Config, error) {
	if path == "" {
		return defaults(), nil
	}
	file, err := os.Open(path)
	if err != nil {
		return Config{}, err
	}
	defer file.Close()

	cfg, err := decode(file)
	if err != nil {
		return Config{}, fmt.Errorf("config %s: %w", path, err)
	}
	return cfg, nil
}

func decode(r io.Reader) (Config, error) {
	// Keep the mutable YAML definitions out of the runtime configuration.
	target := &struct {
		Config        `yaml:",inline"`
		Tools         []*registry.Definition `yaml:"tools"`
		Credentials   authConfig             `yaml:"auth"`
		Authorization policyConfig           `yaml:"policy"`
	}{Config: defaults()}
	dec := yaml.NewDecoder(r)
	dec.KnownFields(true)
	err := dec.Decode(&target)
	if errors.Is(err, io.EOF) || target == nil {
		return Config{}, errors.New("empty configuration")
	}
	if err != nil {
		return Config{}, err
	}
	if err := dec.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		if err != nil {
			return Config{}, err
		}
		return Config{}, errors.New("expected a single YAML document")
	}
	if err := target.Config.validate(); err != nil {
		return Config{}, err
	}
	// A slice of values would let the decoder silently skip null entries.
	definitions := make([]registry.Definition, len(target.Tools))
	for i, def := range target.Tools {
		if def == nil {
			return Config{}, fmt.Errorf("tools[%d]: expected a tool definition", i)
		}
		definitions[i] = *def
	}
	target.Registry, err = registry.New(definitions)
	if err != nil {
		return Config{}, err
	}
	target.Auth, err = target.Credentials.load()
	if err != nil {
		return Config{}, err
	}
	target.Policy, err = target.Authorization.load(target.Credentials, target.Registry)
	if err != nil {
		return Config{}, err
	}
	if err := target.Executor.load(target.Registry, target.Auth); err != nil {
		return Config{}, err
	}
	return target.Config, nil
}

func (c Config) validate() error {
	if c.Server.MaxRequestBytes <= 0 {
		return errors.New("server.max_request_bytes must be positive")
	}
	addr, err := netip.ParseAddrPort(c.Server.Listen)
	if err != nil || addr.Port() == 0 {
		return errors.New("server.listen must be an IP address and port in range 1-65535")
	}
	for _, field := range []struct {
		name  string
		value time.Duration
	}{
		{"read_header_timeout", c.Server.ReadHeaderTimeout},
		{"read_timeout", c.Server.ReadTimeout},
		{"write_timeout", c.Server.WriteTimeout},
		{"idle_timeout", c.Server.IdleTimeout},
		{"shutdown_timeout", c.Server.ShutdownTimeout},
	} {
		if field.value <= 0 {
			return fmt.Errorf("server.%s must be positive", field.name)
		}
	}
	switch c.Log.Level {
	case slog.LevelDebug, slog.LevelInfo, slog.LevelWarn, slog.LevelError:
	default:
		return errors.New("log.level must be debug, info, warn or error")
	}
	if c.Log.Format != "json" && c.Log.Format != "text" {
		return errors.New("log.format must be json or text")
	}
	return nil
}
