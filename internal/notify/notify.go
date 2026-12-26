// Package notify 產生站內與郵件通知。只有使用者操作會通知；匯入與同步不通知。
package notify

import (
	"context"
	"regexp"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/linuxxunil/oh-my-jira/internal/perm"
	"github.com/linuxxunil/oh-my-jira/internal/store"
)

// Events 由優先到次要；同一次操作每人只收最優先的一則。
var Events = []string{"mentioned", "assigned", "commented", "transitioned", "updated", "created"}

type Event struct {
	Kind  string
	Users []int64 // 僅 mentioned 使用
}

var (
	codeBlocks = regexp.MustCompile(`(?s)\{(code|noformat)[^}]*\}.*?\{(code|noformat)\}`)
	mention    = regexp.MustCompile(`\[~([^\]\s|]+)\]`)
)

// Mentions 回傳文字中提及的使用者 ID（忽略程式碼區塊）。
func Mentions(ctx context.Context, db store.DBTX, text string) ([]int64, error) {
	var names []string
	for _, m := range mention.FindAllStringSubmatch(codeBlocks.ReplaceAllString(text, ""), 100) {
		names = append(names, m[1])
	}
	if len(names) == 0 {
		return nil, nil
	}
	rows, err := db.Query(ctx, `SELECT id FROM users WHERE username = ANY($1::citext[]) OR hq_username = ANY($1::citext[]) ORDER BY id`, names)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// Emit 在同一交易內寫入通知。
func Emit(ctx context.Context, tx pgx.Tx, actorID int64, source string, issueID int64, events ...Event) error {
	if source != "user" || len(events) == 0 {
		return nil
	}
	var projectID int64
	var reporter, assignee *int64
	if err := tx.QueryRow(ctx, `SELECT project_id, reporter_id, assignee_id FROM issues WHERE id=$1`, issueID).Scan(&projectID, &reporter, &assignee); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT user_id FROM watchers WHERE issue_id=$1`, issueID)
	if err != nil {
		return err
	}
	interested, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, p := range []*int64{reporter, assignee} {
		if p != nil {
			interested = append(interested, *p)
		}
	}
	chosen := map[int64]string{}
	for _, kind := range Events {
		for _, e := range events {
			if e.Kind != kind {
				continue
			}
			var targets []int64
			switch kind {
			case "mentioned":
				targets = e.Users
			case "assigned":
				if assignee != nil {
					targets = []int64{*assignee}
				}
			default:
				targets = interested
			}
			for _, u := range targets {
				if _, ok := chosen[u]; !ok && u != actorID {
					chosen[u] = kind
				}
			}
		}
	}
	ids := make([]int64, 0, len(chosen))
	for u := range chosen {
		ids = append(ids, u)
	}
	slices.Sort(ids)
	var actor *int64
	if actorID != 0 {
		actor = &actorID
	}
	for _, id := range ids {
		u, err := store.New(tx).UserByID(ctx, id)
		if err != nil {
			return err
		}
		if !u.Active {
			continue
		}
		set, err := perm.Load(ctx, tx, u)
		if err != nil {
			return err
		}
		if !set.Can(projectID, perm.Browse) {
			continue
		}
		email, inApp := true, true
		err = tx.QueryRow(ctx, `SELECT email, in_app FROM notify_prefs WHERE user_id=$1 AND event=$2`, id, chosen[id]).Scan(&email, &inApp)
		if err != nil && err != pgx.ErrNoRows {
			return err
		}
		email = email && u.Email != ""
		if !email && !inApp {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO notifications (user_id, issue_id, actor_id, event, in_app, email_due)
			VALUES ($1,$2,$3,$4,$5, CASE WHEN $6 THEN now() END)`, id, issueID, actor, chosen[id], inApp, email); err != nil {
			return err
		}
	}
	return nil
}
