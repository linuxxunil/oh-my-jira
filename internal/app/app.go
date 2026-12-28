// Package app 組裝 API 與 worker 共用的元件。
package app

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/linuxxunil/oh-my-jira/internal/agile"
	"github.com/linuxxunil/oh-my-jira/internal/api"
	"github.com/linuxxunil/oh-my-jira/internal/auth"
	"github.com/linuxxunil/oh-my-jira/internal/config"
	"github.com/linuxxunil/oh-my-jira/internal/db"
	"github.com/linuxxunil/oh-my-jira/internal/hq"
	"github.com/linuxxunil/oh-my-jira/internal/importer"
	"github.com/linuxxunil/oh-my-jira/internal/issue"
	"github.com/linuxxunil/oh-my-jira/internal/jobs"
	"github.com/linuxxunil/oh-my-jira/internal/mail"
	"github.com/linuxxunil/oh-my-jira/internal/notify"
	"github.com/linuxxunil/oh-my-jira/internal/search"
	"github.com/linuxxunil/oh-my-jira/internal/secret"
	"github.com/linuxxunil/oh-my-jira/internal/store"
	"github.com/linuxxunil/oh-my-jira/internal/structure"
)

type App struct {
	Cfg  config.Config
	Pool *pgxpool.Pool
	Auth *auth.Service
	Mail mail.Sender
	HQ   *hq.Client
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
	a := &App{Cfg: cfg, Pool: pool}
	a.Auth = &auth.Service{Pool: pool, LDAP: auth.LDAPConfig{URL: cfg.LDAPURL, BindDN: cfg.LDAPBindDN, BindPassword: cfg.LDAPBindPassword,
		BaseDN: cfg.LDAPBaseDN, UserFilter: cfg.LDAPUserFilter, LoginAttr: cfg.LDAPLoginAttr, StartTLS: cfg.LDAPStartTLS, AllowPlaintext: cfg.LDAPAllowPlaintext}}
	a.Mail = mail.SMTP{Addr: cfg.SMTPAddr, From: cfg.SMTPFrom, Username: cfg.SMTPUsername, Password: cfg.SMTPPassword, AllowPlaintext: cfg.SMTPAllowPlaintext}
	if cfg.HQBaseURL != "" {
		a.HQ = hq.New(cfg.HQBaseURL, cfg.HQConcurrency, time.Duration(float64(time.Second)/cfg.HQRate))
	}
	return a, nil
}

func (a *App) Close() { a.Pool.Close() }

// Handler 回傳 HTTP 入口。API 行程不得持有權杖私鑰。
func (a *App) Handler() (http.Handler, error) {
	if a.Cfg.TokenPrivateKey != "" {
		return nil, errors.New("API 不可設定 OHJ_TOKEN_PRIVATE_KEY；私鑰只給 worker")
	}
	deps := api.Deps{Cfg: a.Cfg, Pool: a.Pool, Auth: a.Auth, HQ: a.HQ, Issues: a.Issues(), Search: a.Search(),
		Structures: &structure.Service{Pool: a.Pool, Issues: a.Issues(), Search: a.Search()},
		Agile:      &agile.Service{Pool: a.Pool, Issues: a.Issues(), Search: a.Search()}}
	if a.Cfg.TokenPublicKey != "" {
		sealer, err := secret.NewSealer(a.Cfg.TokenPublicKey)
		if err != nil {
			return nil, fmt.Errorf("OHJ_TOKEN_PUBLIC_KEY: %w", err)
		}
		deps.Sealer = sealer
	}
	return api.New(deps), nil
}

// Command 執行管理指令。
func (a *App) Command(ctx context.Context, args []string) error {
	switch {
	case args[0] == "create-admin" && len(args) == 2:
		fmt.Fprint(os.Stderr, "密碼（12～72 位元組）：")
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return err
		}
		return a.Auth.CreateLocalAdmin(ctx, args[1], strings.TrimRight(line, "\r\n"))
	}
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

// PrintKeys 產生一組權杖金鑰。
func PrintKeys() error {
	pub, priv, err := secret.GenerateKeys()
	if err != nil {
		return err
	}
	fmt.Printf("OHJ_TOKEN_PUBLIC_KEY=%s\nOHJ_TOKEN_PRIVATE_KEY=%s\n", pub, priv)
	return nil
}

// RunWorker 執行背景工作直到 ctx 結束。只有 worker 持有權杖私鑰。
func (a *App) RunWorker(ctx context.Context) error {
	tokens := &jobs.Tokens{Pool: a.Pool, HQ: a.HQ, Mail: a.Mail, OpsEmail: a.Cfg.OpsEmail, ServiceExpires: a.Cfg.HQServiceTokenExpires}
	if a.Cfg.TokenPrivateKey != "" {
		opener, err := secret.NewOpener(a.Cfg.TokenPrivateKey)
		if err != nil {
			return fmt.Errorf("OHJ_TOKEN_PRIVATE_KEY: %w", err)
		}
		tokens.Opener = opener
	}
	tasks := []jobs.Task{
		{Name: "heartbeat", Every: 10 * time.Second, Run: a.heartbeat},
		{Name: "token-reminder", Every: 6 * time.Hour, Run: tokens.Remind},
		{Name: "token-revalidate", Every: time.Hour, Run: tokens.Revalidate},
		{Name: "mail", Every: 5 * time.Second, Run: func(ctx context.Context) error {
			if a.Cfg.SMTPAddr == "" {
				return nil
			}
			return notify.SendDue(ctx, a.Pool, a.Mail, a.Cfg.BaseURL)
		}},
		{Name: "session-cleanup", Every: time.Hour, Run: func(ctx context.Context) error { return store.New(a.Pool).DeleteExpiredSessions(ctx) }},
	}
	if a.Cfg.BackupExpected {
		backup := &jobs.Backup{Pool: a.Pool, Mail: a.Mail, OpsEmail: a.Cfg.OpsEmail}
		tasks = append(tasks, jobs.Task{Name: "backup-watch", Every: 5 * time.Minute, Run: backup.Watch})
	}
	if a.HQ != nil {
		location, err := time.LoadLocation(a.Cfg.Timezone)
		if err != nil {
			location = time.UTC
		}
		imports := &importer.Service{Pool: a.Pool, HQ: a.HQ, Token: a.Cfg.HQServiceToken, Files: a.Cfg.AttachmentDir,
			Window: a.Cfg.HQWindow, Location: location, Mail: a.Mail, OpsEmail: a.Cfg.OpsEmail,
			Env: string(a.Cfg.Env), VerifiedOps: a.Cfg.HQVerifiedOps}
		if a.Cfg.HQWrite {
			writer, err := hq.NewWriter(a.HQ, string(a.Cfg.Env), true)
			if err != nil {
				slog.Warn("回寫未啟用", "err", err)
			}
			imports.Writer = writer
		}
		if search := a.Search(); search != nil {
			imports.CheckJQL = search.Validate
		}
		tasks = append(tasks, jobs.Task{Name: "hq-import", Every: 5 * time.Second, Run: imports.RunPending})
	}
	if s := a.Search(); s != nil {
		tasks = append(tasks,
			jobs.Task{Name: "search-index", Every: time.Second, Run: quiet(func(ctx context.Context) error { return s.Drain(ctx) })},
			// 索引遺失（例如還原後）時自動重建
			jobs.Task{Name: "search-ensure", Every: 30 * time.Second, Run: quiet(s.Ensure)},
			jobs.Task{Name: "search-rebuild", Every: 10 * time.Second, Run: s.RunRequested},
			jobs.Task{Name: "search-check", Every: 24 * time.Hour, Run: func(ctx context.Context) error {
				n, err := s.Check(ctx)
				if n > 0 {
					slog.Warn("搜尋索引與資料庫不一致，已排入重新索引", "count", n)
				}
				return err
			}})
	}
	jobs.Run(ctx, tasks)
	return nil
}

func (a *App) heartbeat(ctx context.Context) error {
	_, err := a.Pool.Exec(ctx, `INSERT INTO worker_heartbeat(id,beat_at) VALUES(1,now()) ON CONFLICT (id) DO UPDATE SET beat_at=now()`)
	return err
}

// Issues 回傳 issue 服務。
func (a *App) Issues() *issue.Service {
	return &issue.Service{Pool: a.Pool, Files: a.Cfg.AttachmentDir}
}

// Search 回傳搜尋服務；未設定 OpenSearch 時回傳 nil。
func (a *App) Search() *search.Service {
	if a.Cfg.OpenSearchURL == "" {
		return nil
	}
	location, err := time.LoadLocation(a.Cfg.Timezone)
	if err != nil {
		slog.Warn("時區無法辨識，改用 UTC", "timezone", a.Cfg.Timezone, "err", err)
		location = time.UTC
	}
	return &search.Service{Pool: a.Pool, URL: a.Cfg.OpenSearchURL, Index: a.Cfg.OpenSearchIndex, Location: location}
}

// quiet 讓持續故障的高頻工作只在狀態改變時記錄。
func quiet(run func(context.Context) error) func(context.Context) error {
	failing := false
	return func(ctx context.Context) error {
		err := run(ctx)
		switch {
		case err == nil && failing:
			failing = false
			slog.Info("搜尋服務恢復")
		case err != nil && !failing:
			failing = true
			return err
		}
		return nil
	}
}
