// Package jobs 是 worker 執行的背景工作。
package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/linuxxunil/oh-my-jira/internal/hq"
	"github.com/linuxxunil/oh-my-jira/internal/mail"
	"github.com/linuxxunil/oh-my-jira/internal/secret"
	"github.com/linuxxunil/oh-my-jira/internal/store"
)

type Tokens struct {
	Pool     *pgxpool.Pool
	Opener   *secret.Opener
	HQ       *hq.Client
	Mail     mail.Sender
	OpsEmail string
	// ServiceExpires 是服務權杖到期日（YYYY-MM-DD），空白表示未設定。
	ServiceExpires string
}

// remindService 在服務權杖到期前 14 天通知維運負責人，每個到期日一次。
func (t *Tokens) remindService(ctx context.Context) error {
	if t.ServiceExpires == "" || t.OpsEmail == "" {
		return nil
	}
	expires, err := time.Parse(time.DateOnly, t.ServiceExpires)
	if err != nil {
		return fmt.Errorf("OHJ_HQ_SERVICE_TOKEN_EXPIRES: %w", err)
	}
	if time.Until(expires) > 14*24*time.Hour {
		return nil
	}
	var done bool
	if err := t.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM app_state WHERE key='service_token_reminded' AND value=$1)`, t.ServiceExpires).Scan(&done); err != nil || done {
		return err
	}
	if err := t.Mail.Send(t.OpsEmail, "服務權杖即將到期", "總部服務權杖將於 "+t.ServiceExpires+" 到期，請更新設定。"); err != nil {
		return err
	}
	_, err = t.Pool.Exec(ctx, `INSERT INTO app_state(key,value) VALUES('service_token_reminded',$1)
		ON CONFLICT (key) DO UPDATE SET value=$1, updated_at=now()`, t.ServiceExpires)
	return err
}

// Decrypt 解密某使用者的權杖並留下稽核紀錄。
func (t *Tokens) Decrypt(ctx context.Context, userID int64, purpose string) (string, error) {
	if t.Opener == nil {
		return "", errors.New("未設定權杖私鑰")
	}
	q := store.New(t.Pool)
	row, err := q.HQToken(ctx, userID)
	if err != nil {
		return "", err
	}
	if err := q.LogTokenAccess(ctx, store.LogTokenAccessParams{UserID: userID, Purpose: purpose}); err != nil {
		return "", err
	}
	return t.Opener.Open(userID, row.Ciphertext)
}

// Remind 在到期前 14 天寄信給本人與維運負責人，每枚權杖一次。
func (t *Tokens) Remind(ctx context.Context) error {
	q := store.New(t.Pool)
	rows, err := q.TokensToRemind(ctx)
	if err != nil {
		return err
	}
	var errs []error
	if err := t.remindService(ctx); err != nil {
		errs = append(errs, err)
	}
	for _, r := range rows {
		date := r.ExpiresAt.Time.Format("2006-01-02")
		subject := "總部權杖即將到期"
		body := fmt.Sprintf("%s 的總部權杖將於 %s 到期，請登入 oh-my-jira 重新登錄。", r.DisplayName, date)
		if r.Locale == "en" {
			subject = "Your HQ token is about to expire"
			body = fmt.Sprintf("The HQ token of %s expires on %s. Please sign in to oh-my-jira and register a new one.", r.DisplayName, date)
		}
		sent := false
		for _, to := range []string{r.Email, t.OpsEmail} {
			if to == "" {
				continue
			}
			if err := t.Mail.Send(to, subject, body); err != nil {
				errs = append(errs, err)
				continue
			}
			sent = true
		}
		if sent {
			if err := q.MarkTokenReminded(ctx, r.UserID); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// Revalidate 以權杖呼叫總部，被拒絕時標示失效並通知擁有者；總部連不上則不改變狀態。
func (t *Tokens) Revalidate(ctx context.Context) error {
	if t.HQ == nil || t.Opener == nil {
		return nil
	}
	q := store.New(t.Pool)
	ids, err := q.TokensToRevalidate(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		token, err := t.Decrypt(ctx, id, "revalidate")
		if err != nil {
			slog.Error("解密權杖失敗", "user", id, "err", err)
			continue
		}
		status := "valid"
		if _, err := t.HQ.Myself(ctx, token); errors.Is(err, hq.ErrUnauthorized) {
			status = "invalid"
		} else if err != nil {
			slog.Warn("無法向總部驗證權杖", "user", id, "err", err)
			continue
		}
		if err := q.SetTokenStatus(ctx, store.SetTokenStatusParams{UserID: id, Status: status}); err != nil {
			return err
		}
		if status == "invalid" {
			if u, err := q.UserByID(ctx, id); err == nil && u.Email != "" {
				if err := t.Mail.Send(u.Email, "總部權杖已失效", "總部拒絕了你的權杖，回寫已停用。請登入 oh-my-jira 重新登錄。"); err != nil {
					slog.Warn("寄送權杖失效通知失敗", "err", err)
				}
			}
		}
	}
	return nil
}
