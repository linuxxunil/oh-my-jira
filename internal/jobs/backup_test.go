package jobs_test

import (
	"context"
	"testing"

	"github.com/linuxxunil/oh-my-jira/internal/jobs"
	"github.com/linuxxunil/oh-my-jira/internal/testdb"
)

type outbox []string

func (o *outbox) Send(to, subject, _ string) error {
	*o = append(*o, to+" "+subject)
	return nil
}

func TestBackupWatch(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	var sent outbox
	b := &jobs.Backup{Pool: pool, Mail: &sent, OpsEmail: "ops@example.test"}
	watch := func(want int) {
		t.Helper()
		if err := b.Watch(ctx); err != nil {
			t.Fatal(err)
		}
		if len(sent) != want {
			t.Fatal(sent)
		}
	}
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	watch(0) // 剛開始監看
	exec(`UPDATE app_state SET updated_at = now() - interval '2 hours' WHERE key='backup_expected_since'`)
	watch(1)
	watch(1) // 一天內不重複
	exec(`INSERT INTO app_state(key,value) VALUES('backup_last_success','')`)
	watch(1)
	exec(`UPDATE app_state SET updated_at = now() - interval '2 hours' WHERE key='backup_last_success'`)
	watch(2) // 恢復後再次逾時會再通知
}
