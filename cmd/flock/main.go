package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/gofiber/fiber/v3"

	"github.com/huginn/huginn-flock/internal/config"
	flockhttp "github.com/huginn/huginn-flock/internal/http"
	"github.com/huginn/huginn-flock/internal/logging"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	fs := flag.NewFlagSet("flock", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}

	rest := fs.Args()
	command := "serve"
	if len(rest) > 0 {
		command = rest[0]
		if len(rest) > 1 {
			fmt.Fprintf(os.Stderr, "flock: unexpected arguments: %v\n", rest[1:])
			return 2
		}
	}

	switch command {
	case "serve":
		return serve()
	default:
		fmt.Fprintf(os.Stderr, "flock: unknown command %q (supported: serve)\n", command)
		return 2
	}
}

func serve() int {
	cfg, err := config.Load(os.Getenv("FLOCK_CONFIG"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "flock: %v\n", err)
		return 1
	}

	level, err := config.ParseLogLevel(cfg.LogLevel)
	if err != nil {
		fmt.Fprintf(os.Stderr, "flock: %v\n", err)
		return 1
	}
	logger := logging.New(level, cfg.LogFormat)

	app := flockhttp.New(flockhttp.Options{
		Name:         cfg.Name,
		Logger:       logger,
		ReadTimeout:  cfg.ReadTimeout.Std(),
		WriteTimeout: cfg.WriteTimeout.Std(),
		IdleTimeout:  cfg.IdleTimeout.Std(),
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		<-ctx.Done()
		logger.Info("shutdown requested")
	}()

	ln, err := net.Listen("tcp", cfg.Address())
	if err != nil {
		logger.Error("listen failed", "addr", cfg.Address(), "error", err)
		return 1
	}

	logger.Info("flock starting",
		"addr", ln.Addr().String(),
		"env", cfg.Env,
		"api_version", flockhttp.APIVersion,
	)

	err = app.Listener(ln, fiber.ListenConfig{
		GracefulContext:       ctx,
		ShutdownTimeout:       cfg.ShutdownTimeout.Std(),
		DisableStartupMessage: true,
	})
	if err != nil && !errors.Is(err, context.Canceled) {
		logger.Error("server stopped with error", "error", err)
		return 1
	}

	logger.Info("flock stopped")
	return 0
}
