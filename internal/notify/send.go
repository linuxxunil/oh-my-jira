package notify

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/linuxxunil/oh-my-jira/internal/mail"
	"github.com/linuxxunil/oh-my-jira/internal/perm"
	"github.com/linuxxunil/oh-my-jira/internal/store"
)

var phrases = map[string]map[string]string{
	"zh-TW": {"mentioned": "提及了你", "assigned": "指派給你", "commented": "新增了留言", "transitioned": "變更了狀態", "updated": "更新了議題", "created": "建立了議題"},
	"en":    {"mentioned": "mentioned you", "assigned": "assigned to you", "commented": "commented", "transitioned": "changed the status", "updated": "updated the issue", "created": "created the issue"},
}

const maxAttempts = 10

// SendDue 寄出到期的通知信。失敗者以倍增的間隔重試，不影響使用者原本的操作。
func SendDue(ctx context.Context, pool *pgxpool.Pool, sender mail.Sender, baseURL string) error {
	var errs []error
	for range 200 {
		done := false
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			var id, userID, projectID int64
			var event, to, locale, key, summary string
			var actor *string
			var attempts int
			err := tx.QueryRow(ctx, `SELECT n.id, n.event, u.email, u.locale, i.key, i.summary, a.display_name, n.email_attempts, n.user_id, i.project_id
				FROM notifications n JOIN users u ON u.id=n.user_id JOIN issues i ON i.id=n.issue_id LEFT JOIN users a ON a.id=n.actor_id
				WHERE n.email_due <= now() ORDER BY n.email_due LIMIT 1 FOR UPDATE OF n SKIP LOCKED`).
				Scan(&id, &event, &to, &locale, &key, &summary, &actor, &attempts, &userID, &projectID)
			if errors.Is(err, pgx.ErrNoRows) {
				done = true
				return nil
			}
			if err != nil {
				return err
			}
			// 排入後才停用或收回權限者不寄
			u, err := store.New(tx).UserByID(ctx, userID)
			if err != nil {
				return err
			}
			set, err := perm.Load(ctx, tx, u)
			if err != nil {
				return err
			}
			if !u.Active || !set.Can(projectID, perm.Browse) {
				_, err = tx.Exec(ctx, `UPDATE notifications SET email_due=NULL WHERE id=$1`, id)
				return err
			}
			if phrases[locale] == nil {
				locale = "zh-TW"
			}
			who := ""
			if actor != nil {
				who = *actor + " "
			}
			subject := fmt.Sprintf("[%s] %s%s: %s", key, who, phrases[locale][event], summary)
			body := fmt.Sprintf("%s%s\n\n%s %s\n%s/browse/%s", who, phrases[locale][event], key, summary, baseURL, key)
			if err := sender.Send(to, subject, body); err != nil {
				slog.Warn("通知信寄送失敗，稍後重試", "notification", id, "err", err)
				if attempts+1 >= maxAttempts {
					_, err = tx.Exec(ctx, `UPDATE notifications SET email_due=NULL, email_attempts=email_attempts+1 WHERE id=$1`, id)
				} else {
					_, err = tx.Exec(ctx, `UPDATE notifications SET email_attempts=email_attempts+1,
						email_due=now() + make_interval(mins => least(power(2, email_attempts)::int, 360)) WHERE id=$1`, id)
				}
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE notifications SET email_due=NULL, emailed_at=now() WHERE id=$1`, id)
			return err
		})
		if err != nil {
			errs = append(errs, err)
			break
		}
		if done {
			break
		}
	}
	return errors.Join(errs...)
}
