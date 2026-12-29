package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/haonox/Aegis/internal/config"
	"github.com/haonox/Aegis/internal/server"
)

const version = "v0.1.0"

func main() {
	// Treat a closed audit pipe as a write error so the logger can report it.
	signal.Ignore(syscall.SIGPIPE)
	os.Exit(execute(os.Args[1:], os.Stdout, os.Stderr))
}

func execute(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("aegis", flag.ContinueOnError)
	flags.SetOutput(stderr)
	path := flags.String("config", "", "path to a YAML configuration file (optional)")
	check := flags.Bool("check-config", false, "validate configuration and exit")
	showVersion := flags.Bool("version", false, "print version and exit")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 {
		flags.Usage()
		return 2
	}
	if *showVersion {
		fmt.Fprintln(stdout, "aegis", version)
		return 0
	}

	cfg, err := config.Load(*path)
	if err != nil {
		fmt.Fprintln(stderr, "aegis:", err)
		return 1
	}
	if *check {
		fmt.Fprintln(stdout, "configuration valid")
		return 0
	}

	logger := newLogger(stderr, cfg.Log)
	logger.Info("gateway configuration loaded", "tools", cfg.Registry.Len(),
		"principals", cfg.Auth.Len(), "policy_version", cfg.Policy.Version())
	if err := run(cfg, logger, stdout); err != nil {
		logger.Error("server failed", "error", err)
		return 1
	}
	logger.Info("stopped")
	return 0
}

func newLogger(out io.Writer, cfg config.Log) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.Level}
	var handler slog.Handler = slog.NewJSONHandler(out, opts)
	if cfg.Format == "text" {
		handler = slog.NewTextHandler(out, opts)
	}
	return slog.New(handler).With("service", "aegis", "version", version)
}

func run(cfg config.Config, logger *slog.Logger, auditOut io.Writer) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	ln, err := net.Listen("tcp", cfg.Server.Listen)
	if err != nil {
		return err
	}
	return server.Run(ctx, ln, cfg, logger, auditOut)
}
