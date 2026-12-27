package issue

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/linuxxunil/oh-my-jira/internal/perm"
	"github.com/linuxxunil/oh-my-jira/internal/rank"
)

// Schedule 是 backlog 與看板上的排程變更。
type Schedule struct {
	// SetSprint 為 true 時把 issue 移到 SprintID（nil 表示 backlog）。
	SetSprint bool
	SprintID  *int64
	// BeforeKey、AfterKey 擇一指定新的排序位置；皆空表示不改順序。
	BeforeKey string
	AfterKey  string
}

const rankLock = 0x6f686a52414e4b // 排序鍵的計算需互斥

// Reschedule 調整 sprint 與排序。已完成的 sprint 不可再放入。
func (s *Service) Reschedule(ctx context.Context, a Actor, id int64, in Schedule) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if in.BeforeKey != "" || in.AfterKey != "" {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, int64(rankLock)); err != nil {
				return err
			}
		}
		i, err := editable(ctx, tx, a, id, perm.Edit)
		if err != nil {
			return err
		}
		if in.SetSprint {
			if err := setSprint(ctx, tx, a, i, in.SprintID); err != nil {
				return err
			}
		}
		neighbour := in.BeforeKey
		if neighbour == "" {
			neighbour = in.AfterKey
		}
		if neighbour == "" {
			return nil
		}
		other, err := Find(ctx, tx, neighbour)
		if err != nil {
			return err
		}
		if other == i.ID {
			return nil
		}
		var low, high string
		if in.BeforeKey != "" {
			err = tx.QueryRow(ctx, `SELECT rank, coalesce((SELECT max(rank) FROM issues WHERE rank < o.rank AND id <> $2), '')
				FROM issues o WHERE id=$1`, other, i.ID).Scan(&high, &low)
		} else {
			err = tx.QueryRow(ctx, `SELECT rank, coalesce((SELECT min(rank) FROM issues WHERE rank > o.rank AND id <> $2), '')
				FROM issues o WHERE id=$1`, other, i.ID).Scan(&low, &high)
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE issues SET rank=$2 WHERE id=$1`, i.ID, rank.Between(low, high))
		return err
	})
}

func setSprint(ctx context.Context, tx pgx.Tx, a Actor, i Issue, sprint *int64) error {
	var old *int64
	var oldName, newName string
	if err := tx.QueryRow(ctx, `SELECT i.sprint_id, coalesce(s.name,'') FROM issues i LEFT JOIN sprints s ON s.id=i.sprint_id WHERE i.id=$1`, i.ID).Scan(&old, &oldName); err != nil {
		return err
	}
	if (old == nil && sprint == nil) || (old != nil && sprint != nil && *old == *sprint) {
		return nil
	}
	if sprint != nil {
		var board int64
		err := tx.QueryRow(ctx, `SELECT s.name, b.project_id FROM sprints s JOIN boards b ON b.id=s.board_id
			WHERE s.id=$1 AND s.state <> 'closed'`, *sprint).Scan(&newName, &board)
		// 看不到的看板，其 sprint 視同不存在
		if isNoRows(err) || (err == nil && !a.Perms.Can(board, perm.Browse)) {
			return &FieldError{"invalid_value", "sprint"}
		}
		if err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE issues SET sprint_id=$2, updated_at=now() WHERE id=$1`, i.ID, sprint); err != nil {
		return err
	}
	item := Item{Field: "sprint", FromText: oldName, ToText: newName}
	if old != nil {
		item.From = *old
	}
	if sprint != nil {
		item.To = *sprint
	}
	return record(ctx, tx, i.ID, a, []Item{item})
}
