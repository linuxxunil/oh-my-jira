package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/linuxxunil/oh-my-jira/internal/hq"
	"github.com/linuxxunil/oh-my-jira/internal/workflow"
)

// 從總部可讀取的資料重建 workflow：各類型的狀態清單、取樣 issue 目前可執行的轉換、
// 已匯入的狀態變更歷史。結果只寫成草稿，由管理員確認後發布並指定給專案。

const samplesPerStatus = 3

var screenNames = map[string]string{
	"resolution": "resolutionId", "comment": "comment", "assignee": "assigneeId", "priority": "priorityId",
	"fixVersions": "fixVersionIds", "versions": "affectedVersionIds", "components": "componentIds", "labels": "labels",
	"description": "description", "environment": "environment", "duedate": "duedate",
}

func (j *job) workflows(ctx context.Context) error {
	for _, key := range j.run.Projects {
		var project int64
		err := j.Pool.QueryRow(ctx, `SELECT id FROM projects WHERE key=$1 AND hq_id IS NOT NULL`, key).Scan(&project)
		if errors.Is(err, pgx.ErrNoRows) {
			j.note(ctx, "workflow", key, "failed", "尚未匯入此專案")
			continue
		}
		if err != nil {
			return err
		}
		types, err := j.HQ.ProjectStatuses(ctx, j.Token, key)
		if err == nil {
			for _, t := range types {
				if err = j.rebuild(ctx, project, key, t); err != nil {
					break
				}
			}
		}
		if err != nil {
			if errors.Is(err, hq.ErrUnauthorized) || ctx.Err() != nil {
				return err
			}
			j.note(ctx, "workflow", key, "failed", err.Error())
		}
	}
	return nil
}

type edge struct {
	hqID, name string
	to         int64
}

type found struct {
	from   []int64
	sample string
	screen []workflow.ScreenField
}

func (j *job) rebuild(ctx context.Context, project int64, key string, t hq.ProjectStatuses) error {
	var typeID int64
	err := j.Pool.QueryRow(ctx, `SELECT id FROM issue_types WHERE project_id=$1 AND hq_id=$2`, project, t.ID).Scan(&typeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // 沒有匯入任何這個類型的 issue
	}
	if err != nil {
		return err
	}
	var d workflow.Definition
	add := func(id int64) {
		if !slices.Contains(d.Statuses, id) {
			d.Statuses = append(d.Statuses, id)
		}
	}
	names := map[string]int64{}
	var todo []int64
	status := func(s hq.Status) (int64, error) {
		id, err := j.status(ctx, s)
		if err == nil {
			add(id)
			names[s.Name] = id
		}
		return id, err
	}
	for _, s := range t.Statuses {
		id, err := status(s)
		if err != nil {
			return err
		}
		if category(s.StatusCategory.Key) == "todo" {
			todo = append(todo, id)
		}
	}
	if len(d.Statuses) == 0 {
		return nil
	}

	// 目前可執行的轉換
	edges := map[edge]*found{}
	var order []edge
	sampled := map[int64]bool{}
	for _, s := range t.Statuses {
		rows, err := j.Pool.Query(ctx, `SELECT i.key FROM issues i JOIN statuses st ON st.id=i.status_id
			WHERE i.type_id=$1 AND st.hq_id=$2 AND i.hq_id IS NOT NULL AND NOT i.ref_only
			ORDER BY i.updated_at DESC, i.id LIMIT $3`, typeID, s.ID, samplesPerStatus)
		if err != nil {
			return err
		}
		keys, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, sample := range keys {
			got, err := j.HQ.Transitions(ctx, j.Token, sample)
			if errors.Is(err, hq.ErrNotFound) || errors.Is(err, hq.ErrForbidden) {
				continue
			}
			if err != nil {
				return err
			}
			// 以總部目前狀態為準（本地可能已過時）
			from, err := status(got.Fields.Status)
			if err != nil {
				return err
			}
			if len(got.Transitions) > 0 {
				sampled[from] = true
			}
			for _, tr := range got.Transitions {
				to, err := status(tr.To)
				if err != nil {
					return err
				}
				e := edge{tr.ID, tr.Name, to}
				f := edges[e]
				if f == nil {
					f = &found{sample: sample}
					for field, r := range tr.Fields {
						if local := screenNames[field]; local != "" {
							f.screen = append(f.screen, workflow.ScreenField{Field: local, Required: r.Required})
						}
					}
					slices.SortFunc(f.screen, func(a, b workflow.ScreenField) int { return strings.Compare(a.Field, b.Field) })
					edges[e] = f
					order = append(order, e)
				}
				if !slices.Contains(f.from, from) {
					f.from = append(f.from, from)
				}
			}
		}
	}

	// 變更歷史中實際走過的狀態組合
	rows, err := j.Pool.Query(ctx, `SELECT coalesce(item->>'fromText',''), coalesce(item->>'toText',''), count(*)
		FROM changes c JOIN issues i ON i.id=c.issue_id, jsonb_array_elements(c.items) item
		WHERE i.type_id=$1 AND c.source='import' AND item->>'field'='status' GROUP BY 1,2 ORDER BY 3 DESC, 1, 2`, typeID)
	if err != nil {
		return err
	}
	type step struct {
		From, To string
		Count    int
	}
	steps, err := pgx.CollectRows(rows, pgx.RowToStructByPos[step])
	if err != nil {
		return err
	}
	walked := map[[2]int64]int{}
	var walkedOrder [][2]int64
	for _, s := range steps {
		from, to := names[s.From], names[s.To]
		if from == 0 || to == 0 {
			continue // 已不在目前流程中的狀態
		}
		pair := [2]int64{from, to}
		walked[pair] = s.Count
		walkedOrder = append(walkedOrder, pair)
	}

	covered := map[[2]int64]bool{}
	for n, e := range order {
		f := edges[e]
		count := 0
		for _, from := range f.from {
			pair := [2]int64{from, e.to}
			count += walked[pair]
			covered[pair] = true
		}
		evidence := "總部可用轉換（取樣 " + f.sample + "）"
		if count > 0 {
			evidence += fmt.Sprintf("；變更歷史 %d 次", count)
		}
		d.Transitions = append(d.Transitions, workflow.Transition{
			ID: fmt.Sprintf("hq-%s-%d", e.hqID, n), Name: e.name, From: f.from, To: e.to, Screen: f.screen, HQID: e.hqID, Evidence: evidence,
		})
	}
	label := map[int64]string{}
	for name, id := range names {
		label[id] = name
	}
	for n, pair := range walkedOrder {
		if covered[pair] || pair[0] == pair[1] {
			continue
		}
		d.Transitions = append(d.Transitions, workflow.Transition{
			ID: fmt.Sprintf("history-%d", n), Name: "轉為 " + label[pair[1]], From: []int64{pair[0]}, To: pair[1],
			Evidence: fmt.Sprintf("僅見於變更歷史（%d 次）", walked[pair]), Unverified: true,
		})
	}
	for _, id := range d.Statuses {
		if !sampled[id] {
			d.UnverifiedStatuses = append(d.UnverifiedStatuses, id)
		}
	}
	d.Initial = d.Statuses[0]
	if len(todo) > 0 {
		d.Initial = todo[0]
	}
	// 歷史中最早的狀態是更好的起始狀態證據
	var first string
	err = j.Pool.QueryRow(ctx, `SELECT f FROM (SELECT DISTINCT ON (c.issue_id) item->>'fromText' AS f
		FROM changes c JOIN issues i ON i.id=c.issue_id, jsonb_array_elements(c.items) item
		WHERE i.type_id=$1 AND c.source='import' AND item->>'field'='status' ORDER BY c.issue_id, c.at, c.id) x
		GROUP BY f ORDER BY count(*) DESC, f LIMIT 1`, typeID).Scan(&first)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if id := names[first]; id != 0 {
		d.Initial = id
	}
	if err := d.Validate(); err != nil {
		return fmt.Errorf("%s %s 的重建結果不一致: %w", key, t.Name, err)
	}

	name := key + " " + t.Name + "（總部重建）"
	draft, err := json.Marshal(d)
	if err != nil {
		return err
	}
	// 尚未發布的定義只有狀態、沒有轉換；已發布的定義不會被覆蓋
	empty, err := json.Marshal(workflow.Definition{Statuses: d.Statuses, Initial: d.Initial, Transitions: []workflow.Transition{}})
	if err != nil {
		return err
	}
	if _, err := j.Pool.Exec(ctx, `INSERT INTO workflows (name, definition, draft) VALUES ($1,$2,$3)
		ON CONFLICT (name) DO UPDATE SET draft=$3, updated_at=now()`, name, empty, draft); err != nil {
		return err
	}
	j.count("workflow").OK++
	for _, problem := range walk(d) {
		j.note(ctx, "workflow", name, "skipped", fmt.Sprintf(problem.text, label[problem.status]))
	}
	return nil
}

type problem struct {
	text   string
	status int64
}

// walk 走通檢查：每個狀態都能從起始狀態到達，且有離開的路。
func walk(d workflow.Definition) []problem {
	seen := map[int64]bool{d.Initial: true}
	for queue := []int64{d.Initial}; len(queue) > 0; queue = queue[1:] {
		for _, t := range d.From(queue[0]) {
			if !seen[t.To] {
				seen[t.To] = true
				queue = append(queue, t.To)
			}
		}
	}
	var out []problem
	for _, s := range d.Statuses {
		if !seen[s] {
			out = append(out, problem{"狀態「%s」從起始狀態走不到", s})
		}
		if len(d.From(s)) == 0 {
			out = append(out, problem{"狀態「%s」沒有任何離開的轉換", s})
		}
	}
	return out
}
