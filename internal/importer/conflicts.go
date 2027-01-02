package importer

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Conflict 是一筆待解決的衝突；Local 與 HQ 是給人看的文字。
type Conflict struct {
	Key        string    `json:"key"`
	Summary    string    `json:"summary"`
	Field      string    `json:"field"`
	Name       string    `json:"name"` // 自訂欄位名稱
	Local      string    `json:"local"`
	HQ         string    `json:"hq"`
	DetectedAt time.Time `json:"detectedAt"`
	Overdue    bool      `json:"overdue"`
}

// overdue 判斷是否超過 2 個工作天（週末不計）。
func overdue(from, now time.Time) bool {
	days := 0
	for d := from.AddDate(0, 0, 1); !d.After(now); d = d.AddDate(0, 0, 1) {
		if w := d.Weekday(); w != time.Saturday && w != time.Sunday {
			days++
		}
	}
	return days > 2
}

// display 把快照格式的值轉成可讀文字。
func (s *Service) display(ctx context.Context, field string, value json.RawMessage) (string, error) {
	if value == nil || string(value) == "null" {
		return "", nil
	}
	lookup := map[string]string{
		"priority_id": `SELECT name FROM priorities WHERE id=ANY($1)`, "type_id": `SELECT name FROM issue_types WHERE id=ANY($1)`,
		"assignee_id": `SELECT display_name FROM users WHERE id=ANY($1)`, "reporter_id": `SELECT display_name FROM users WHERE id=ANY($1)`,
		"components": `SELECT name FROM components WHERE id=ANY($1)`, "fix": `SELECT name FROM versions WHERE id=ANY($1)`,
		"affects": `SELECT name FROM versions WHERE id=ANY($1)`, "parent_id": `SELECT key FROM issues WHERE id=ANY($1)`,
		"epic_id": `SELECT key FROM issues WHERE id=ANY($1)`, "parent_link_id": `SELECT key FROM issues WHERE id=ANY($1)`,
	}
	names := func(query string, ids []int64) (string, error) {
		rows, err := s.Pool.Query(ctx, query+` ORDER BY 1`, ids)
		if err != nil {
			return "", err
		}
		list, err := pgx.CollectRows(rows, pgx.RowTo[string])
		return strings.Join(list, ", "), err
	}
	if field == "status" {
		var v struct {
			Status     *int64 `json:"status_id"`
			Resolution *int64 `json:"resolution_id"`
		}
		if err := json.Unmarshal(value, &v); err != nil || v.Status == nil {
			return "", err
		}
		out, err := names(`SELECT name FROM statuses WHERE id=ANY($1)`, []int64{*v.Status})
		if err != nil || v.Resolution == nil {
			return out, err
		}
		resolution, err := names(`SELECT name FROM resolutions WHERE id=ANY($1)`, []int64{*v.Resolution})
		return out + " / " + resolution, err
	}
	if query, ok := lookup[field]; ok {
		var ids []int64
		var one int64
		if json.Unmarshal(value, &one) == nil {
			ids = []int64{one}
		} else if err := json.Unmarshal(value, &ids); err != nil {
			return "", err
		}
		return names(query, ids)
	}
	var text string
	if json.Unmarshal(value, &text) == nil {
		return text, nil
	}
	var list []string
	if json.Unmarshal(value, &list) == nil {
		return strings.Join(list, ", "), nil
	}
	return string(value), nil
}

// Conflicts 列出待解決的衝突，最早偵測的在前。
func (s *Service) Conflicts(ctx context.Context) ([]Conflict, error) {
	type pending struct {
		ID           int64
		Key, Summary string
		Field        string
		Value        json.RawMessage
		DetectedAt   time.Time
	}
	rows, err := s.Pool.Query(ctx, `SELECT i.id, i.key, i.summary, c.field, c.value, c.detected_at FROM hq_conflicts c
		JOIN issues i ON i.id=c.issue_id ORDER BY c.detected_at, i.id, c.field LIMIT 200`)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[pending])
	if err != nil {
		return nil, err
	}
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	out := []Conflict{}
	snapshots := map[int64]snapshot{}
	for _, p := range list {
		current, ok := snapshots[p.ID]
		if !ok {
			if err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
				if current, err = takeSnapshot(ctx, tx, p.ID); err != nil {
					return err
				}
				var parents [3]*int64
				if err := tx.QueryRow(ctx, `SELECT parent_id, epic_id, parent_link_id FROM issues WHERE id=$1`, p.ID).Scan(&parents[0], &parents[1], &parents[2]); err != nil {
					return err
				}
				for n, column := range parentColumns {
					if current.fields[column], err = json.Marshal(parents[n]); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				return nil, err
			}
			snapshots[p.ID] = current
		}
		c := Conflict{Key: p.Key, Summary: p.Summary, Field: p.Field, DetectedAt: p.DetectedAt, Overdue: overdue(p.DetectedAt, now())}
		if id, ok := strings.CutPrefix(p.Field, "custom."); ok {
			if err := s.Pool.QueryRow(ctx, `SELECT name FROM custom_fields WHERE id=$1::bigint`, id).Scan(&c.Name); err != nil {
				return nil, err
			}
		}
		if c.Local, err = s.display(ctx, p.Field, current.fields[p.Field]); err != nil {
			return nil, err
		}
		if c.HQ, err = s.display(ctx, p.Field, p.Value); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}
