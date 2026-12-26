package main

import (
	"context"
	"errors"
	"log/slog"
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
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	a, err := app.New(ctx, cfg)
	if err != nil {
		return err
	}
	defer a.Close()
	if len(args) > 0 && args[0] == "health" {
		var fresh bool
		if err := a.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM worker_heartbeat WHERE beat_at > now() - interval '60 seconds')`).Scan(&fresh); err != nil {
			return err
		}
		if !fresh {
			return errors.New("worker 心跳過舊")
		}
		return nil
	}
	slog.Info("worker 啟動", "env", cfg.Env)
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		if _, err := a.Pool.Exec(ctx, `INSERT INTO worker_heartbeat(id,beat_at) VALUES(1,now()) ON CONFLICT (id) DO UPDATE SET beat_at=now()`); err != nil && ctx.Err() == nil {
			slog.Error("寫入心跳失敗", "err", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}
