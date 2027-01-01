package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/linuxxunil/oh-my-jira/internal/hq"
)

// 看板、sprint 與排序的匯入。已匯入的看板不覆蓋本地設定；
// 本地改過的 issue 不動它的 sprint 與排序。

type localColumn struct {
	Name      string  `json:"name"`
	StatusIDs []int64 `json:"statusIds"`
	WIPLimit  int     `json:"wipLimit"`
}

type sprintPlan struct {
	local int64
	state string
	hqID  int64
}

// stateOrder 決定 issue 曾在多個 sprint 時保留哪一個：進行中 > 未開始 > 已完成。
var stateOrder = map[string]int{"closed": 0, "future": 1, "active": 2}

func (j *job) agile(ctx context.Context) error {
	seenSprint := map[int64]bool{}
	var sprints []sprintPlan
	var ranked []string
	for _, key := range j.run.Projects {
		project, ok := j.meta.projects[key]
		if !ok {
			continue
		}
		boards, err := j.HQ.Boards(ctx, j.Token, key)
		if err != nil {
			if errors.Is(err, hq.ErrUnauthorized) || ctx.Err() != nil {
				return err
			}
			j.note(ctx, "board", key, "failed", err.Error())
			continue
		}
		for _, b := range boards {
			err := j.board(ctx, project, key, b, seenSprint, &sprints, &ranked)
			if err != nil {
				if errors.Is(err, hq.ErrUnauthorized) || ctx.Err() != nil {
					return err
				}
				j.note(ctx, "board", b.Name, "failed", err.Error())
			}
		}
	}
	if err := j.assignSprints(ctx, sprints); err != nil {
		return err
	}
	if err := j.applyRank(ctx, ranked); err != nil {
		return err
	}
	j.note(ctx, "structure", "-", "skipped", "structure_manual")
	return nil
}

const unedited = `hq_id IS NOT NULL AND NOT ref_only AND NOT EXISTS(SELECT 1 FROM changes c WHERE c.issue_id=issues.id AND c.source='user')`

func (j *job) board(ctx context.Context, project int64, key string, b hq.AgileBoard, seen map[int64]bool, sprints *[]sprintPlan, ranked *[]string) error {
	if b.Type != "scrum" && b.Type != "kanban" {
		j.note(ctx, "board", b.Name, "skipped", "不支援的看板類型 "+b.Type)
		return nil
	}
	hqID := strconv.FormatInt(b.ID, 10)
	var id int64
	err := j.Pool.QueryRow(ctx, `SELECT id FROM boards WHERE hq_id=$1`, hqID).Scan(&id)
	switch {
	case err == nil:
		j.count("board").Unchanged++
	case errors.Is(err, pgx.ErrNoRows):
		if id, err = j.newBoard(ctx, project, key, b); err != nil {
			return err
		}
		j.count("board").OK++
	default:
		return err
	}
	if b.Type == "scrum" {
		list, err := j.HQ.Sprints(ctx, j.Token, b.ID)
		if err != nil {
			return err
		}
		for _, s := range list {
			// 共用 sprint 會出現在多個看板，只在第一個看到的看板建立
			if seen[s.ID] {
				continue
			}
			seen[s.ID] = true
			local, err := j.sprint(ctx, id, s)
			if err != nil {
				return fmt.Errorf("sprint %s: %w", s.Name, err)
			}
			// 本地已完成、總部尚未完成的 sprint 不再調整成員，避免議題掉進已結束的 sprint
			var frozen bool
			if err := j.Pool.QueryRow(ctx, `SELECT state='closed' AND $2<>'closed' FROM sprints WHERE id=$1`, local, s.State).Scan(&frozen); err != nil {
				return err
			}
			if !frozen {
				*sprints = append(*sprints, sprintPlan{local: local, state: s.State, hqID: s.ID})
			}
		}
	}
	keys, err := j.HQ.IssueKeys(ctx, j.Token, fmt.Sprintf("board/%d", b.ID))
	if err != nil {
		return err
	}
	*ranked = append(*ranked, keys...)
	return nil
}

func (j *job) newBoard(ctx context.Context, project int64, key string, b hq.AgileBoard) (int64, error) {
	config, err := j.HQ.BoardConfig(ctx, j.Token, b.ID)
	if err != nil {
		return 0, err
	}
	columns := []localColumn{}
	for _, c := range config.ColumnConfig.Columns {
		col := localColumn{Name: c.Name, StatusIDs: []int64{}, WIPLimit: c.Max}
		for _, s := range c.Statuses {
			status, ok := j.meta.statuses[s.ID]
			if !ok {
				continue
			}
			col.StatusIDs = append(col.StatusIDs, status)
		}
		columns = append(columns, col)
	}
	if err := j.addLocalStatuses(ctx, columns); err != nil {
		return 0, err
	}
	query := "project = " + key
	text, err := j.HQ.FilterJQL(ctx, j.Token, config.Filter.ID)
	if errors.Is(err, hq.ErrUnauthorized) {
		return 0, err
	}
	if err == nil && j.CheckJQL != nil {
		err = j.CheckJQL(ctx, text)
	}
	if err != nil {
		j.note(ctx, "board", b.Name, "skipped", "篩選條件改用整個專案："+err.Error())
	} else {
		query = text
	}
	raw, err := json.Marshal(columns)
	if err != nil {
		return 0, err
	}
	var id int64
	err = pgx.BeginFunc(ctx, j.Pool, func(tx pgx.Tx) error {
		var filter int64
		name := fmt.Sprintf("%s（總部看板 %d）", b.Name, b.ID)
		if err := tx.QueryRow(ctx, `INSERT INTO filters (owner_id, name, jql) SELECT requested_by,$2,$3 FROM import_runs WHERE id=$1
			ON CONFLICT (owner_id, name) DO UPDATE SET jql=$3 RETURNING id`, j.run.ID, name, query).Scan(&filter); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO filter_shares (filter_id, project_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, filter, project); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO boards (name, type, project_id, filter_id, columns, hq_id) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
			b.Name, b.Type, project, filter, raw, strconv.FormatInt(b.ID, 10)).Scan(&id)
	})
	return id, err
}

func (j *job) sprint(ctx context.Context, board int64, s hq.AgileSprint) (int64, error) {
	if !slices.Contains([]string{"future", "active", "closed"}, s.State) {
		return 0, fmt.Errorf("無法辨識的狀態 %q", s.State)
	}
	start, err := optionalTime(s.StartDate)
	if err != nil {
		return 0, err
	}
	end, err := optionalTime(s.EndDate)
	if err != nil {
		return 0, err
	}
	completed, err := optionalTime(s.CompleteDate)
	if err != nil {
		return 0, err
	}
	hqID := strconv.FormatInt(s.ID, 10)
	state := s.State
	// 本地一個看板同時只能有一個進行中的 sprint
	if state == "active" {
		var busy bool
		if err := j.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM sprints WHERE board_id=$1 AND state='active' AND hq_id IS DISTINCT FROM $2)`, board, hqID).Scan(&busy); err != nil {
			return 0, err
		}
		if busy {
			state = "future"
			j.note(ctx, "sprint", s.Name, "skipped", "看板已有進行中的 sprint，此 sprint 匯入為未開始")
		}
	}
	var id int64
	err = j.Pool.QueryRow(ctx, `INSERT INTO sprints (board_id, name, goal, state, start_at, end_at, completed_at, hq_id) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (hq_id) WHERE hq_id IS NOT NULL DO UPDATE SET hq_id=EXCLUDED.hq_id RETURNING id`,
		board, s.Name, s.Goal, state, start, end, completed, hqID).Scan(&id)
	if err != nil {
		return 0, err
	}
	// 本地開始或完成過的 sprint 不可被總部的舊狀態改回去
	if _, err := mergeHQ(ctx, j.Pool, "sprints", id, map[string]any{"name": s.Name, "goal": s.Goal, "state": state,
		"start_at": start, "end_at": end, "completed_at": completed}); err != nil {
		return 0, err
	}
	j.count("sprint").OK++
	return id, nil
}

// assignSprints 依各 sprint 的成員設定 issue 的 sprint；每張 issue 只寫一次最終結果。
func (j *job) assignSprints(ctx context.Context, sprints []sprintPlan) error {
	slices.SortStableFunc(sprints, func(a, b sprintPlan) int {
		if d := stateOrder[a.state] - stateOrder[b.state]; d != 0 {
			return d
		}
		return int(a.hqID - b.hqID)
	})
	final := map[string]int64{}
	var all []int64
	for _, s := range sprints {
		all = append(all, s.local)
		keys, err := j.HQ.IssueKeys(ctx, j.Token, fmt.Sprintf("sprint/%d", s.hqID))
		if err != nil {
			return err
		}
		for _, k := range keys {
			final[k] = s.local
		}
	}
	if len(all) == 0 {
		return nil
	}
	bySprint := map[int64][]string{}
	keys := []string{}
	for k, s := range final {
		bySprint[s] = append(bySprint[s], k)
		keys = append(keys, k)
	}
	// 已從總部 sprint 移出的
	if _, err := j.Pool.Exec(ctx, `UPDATE issues SET sprint_id=NULL WHERE sprint_id=ANY($1) AND NOT (hq_key=ANY($2)) AND `+unedited, all, keys); err != nil {
		return err
	}
	for sprint, keys := range bySprint {
		if _, err := j.Pool.Exec(ctx, `UPDATE issues SET sprint_id=$1 WHERE hq_key=ANY($2) AND sprint_id IS DISTINCT FROM $1 AND `+unedited, sprint, keys); err != nil {
			return err
		}
	}
	return nil
}

// applyRank 讓匯入的 issue 依總部看板順序排列：把它們現有的排序鍵重新分配，不產生新鍵。
func (j *job) applyRank(ctx context.Context, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	_, err := j.Pool.Exec(ctx, `WITH wanted AS (
			SELECT issues.id, row_number() OVER (ORDER BY min(k.n)) AS n
			FROM unnest($1::text[]) WITH ORDINALITY k(key, n) JOIN issues ON issues.hq_key=k.key
			WHERE `+unedited+` GROUP BY issues.id
		), slots AS (
			SELECT rank, row_number() OVER (ORDER BY rank COLLATE "C", id) AS n FROM issues WHERE id IN (SELECT id FROM wanted)
		)
		UPDATE issues SET rank=slots.rank FROM wanted JOIN slots USING (n) WHERE issues.id=wanted.id AND issues.rank<>slots.rank`, keys)
	return err
}

// addLocalStatuses 把本地建立的狀態併入第一個同類別的欄位。
// 匯入專案在指定重建的 workflow 前，新議題用本地狀態；欄位只對應總部狀態的話卡片會消失。
func (j *job) addLocalStatuses(ctx context.Context, columns []localColumn) error {
	rows, err := j.Pool.Query(ctx, `SELECT id, category FROM statuses ORDER BY id`)
	if err != nil {
		return err
	}
	category := map[int64]string{}
	var local []int64
	var id int64
	var cat string
	if _, err := pgx.ForEachRow(rows, []any{&id, &cat}, func() error { category[id] = cat; return nil }); err != nil {
		return err
	}
	rows, err = j.Pool.Query(ctx, `SELECT id FROM statuses WHERE hq_id IS NULL ORDER BY id`)
	if err != nil {
		return err
	}
	if local, err = pgx.CollectRows(rows, pgx.RowTo[int64]); err != nil {
		return err
	}
	for _, status := range local {
	place:
		for i := range columns {
			for _, have := range columns[i].StatusIDs {
				if category[have] == category[status] {
					columns[i].StatusIDs = append(columns[i].StatusIDs, status)
					break place
				}
			}
		}
	}
	return nil
}
