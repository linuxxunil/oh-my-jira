package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/linuxxunil/oh-my-jira/internal/app"
	"github.com/linuxxunil/oh-my-jira/internal/config"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		slog.Error(err.Error())
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) > 0 && args[0] == "keys" {
		return app.PrintKeys()
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if len(args) > 0 && args[0] == "health" {
		return app.CheckHealth(cfg.Listen)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	a, err := app.New(ctx, cfg)
	if err != nil {
		return err
	}
	defer a.Close()
	if len(args) > 0 {
		return a.Command(ctx, args)
	}
	handler, err := a.Handler()
	if err != nil {
		return err
	}
	srv := &http.Server{Addr: cfg.Listen, Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sh, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_ = srv.Shutdown(sh)
	}()
	slog.Info("API 啟動", "listen", cfg.Listen, "env", cfg.Env)
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		return err
	}
	return nil
}
