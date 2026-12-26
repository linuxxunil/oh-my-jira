// Package app 組裝 API 與 worker 共用的元件。
package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/linuxxunil/oh-my-jira/internal/api"
	"github.com/linuxxunil/oh-my-jira/internal/config"
	"github.com/linuxxunil/oh-my-jira/internal/db"
)

type App struct {
	Cfg  config.Config
	Pool *pgxpool.Pool
}

// New 連線資料庫並套用遷移。
func New(ctx context.Context, cfg config.Config) (*App, error) {
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}
	if err := db.Migrate(ctx, pool); err != nil {
		pool.Close()
		return nil, err
	}
	return &App{Cfg: cfg, Pool: pool}, nil
}

func (a *App) Close() { a.Pool.Close() }

// Handler 回傳 HTTP 入口。
func (a *App) Handler() http.Handler {
	return api.New(api.Deps{Cfg: a.Cfg, Pool: a.Pool})
}

// Command 執行管理指令。
func (a *App) Command(_ context.Context, args []string) error {
	return fmt.Errorf("未知的指令 %q", args[0])
}

// CheckHealth 供容器健康檢查使用。
func CheckHealth(listen string) error {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return err
	}
	if host == "" || strings.HasPrefix(host, "0.") {
		host = "127.0.0.1"
	}
	c := http.Client{Timeout: 5 * time.Second}
	res, err := c.Get("http://" + net.JoinHostPort(host, port) + "/healthz")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New("健康檢查失敗: " + res.Status)
	}
	return nil
}
