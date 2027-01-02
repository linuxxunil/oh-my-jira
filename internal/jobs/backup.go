package jobs

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/linuxxunil/oh-my-jira/internal/mail"
)

// BackupMaxAge 是允許的最長無成功備份時間。
const BackupMaxAge = time.Hour

// Backup 監看備份服務回報的最後成功時間。
type Backup struct {
	Pool     *pgxpool.Pool
	Mail     mail.Sender
	OpsEmail string
}

// BackupState 是管理頁顯示的備份狀態。
type BackupState struct {
	LastSuccess *time.Time `json:"lastSuccess"`
	Overdue     bool       `json:"overdue"`
}

// State 回傳目前狀態。從未成功時，以開始監看的時間起算。
func (b *Backup) State(ctx context.Context) (BackupState, error) {
	var s BackupState
	var since time.Time
	err := b.Pool.QueryRow(ctx, `SELECT updated_at FROM app_state WHERE key='backup_last_success'`).Scan(&since)
	if err == nil {
		s.LastSuccess = &since
	} else if errors.Is(err, pgx.ErrNoRows) {
		err = b.Pool.QueryRow(ctx, `INSERT INTO app_state(key,value) VALUES('backup_expected_since','')
			ON CONFLICT (key) DO UPDATE SET key=EXCLUDED.key RETURNING updated_at`).Scan(&since)
	}
	if err != nil {
		return s, err
	}
	s.Overdue = time.Since(since) > BackupMaxAge
	return s, nil
}

// Watch 在備份逾時時通知維運信箱，每 24 小時最多一次；恢復後重新計算。
func (b *Backup) Watch(ctx context.Context) error {
	s, err := b.State(ctx)
	if err != nil {
		return err
	}
	if !s.Overdue {
		_, err := b.Pool.Exec(ctx, `DELETE FROM app_state WHERE key='backup_alerted_at'`)
		return err
	}
	var recent bool
	if err := b.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM app_state WHERE key='backup_alerted_at' AND updated_at > now() - interval '24 hours')`).Scan(&recent); err != nil {
		return err
	}
	if recent || b.OpsEmail == "" {
		return nil
	}
	last := "從未成功"
	if s.LastSuccess != nil {
		last = s.LastSuccess.Format(time.RFC3339)
	}
	if err := b.Mail.Send(b.OpsEmail, "備份已超過 1 小時未成功", "最後一次成功備份："+last+"。請檢查 backup 服務記錄與備份目的地。"); err != nil {
		return err
	}
	_, err = b.Pool.Exec(ctx, `INSERT INTO app_state(key,value) VALUES('backup_alerted_at','') ON CONFLICT (key) DO UPDATE SET updated_at=now()`)
	return err
}
