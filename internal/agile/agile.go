// Package agile 提供看板、backlog、sprint 與版本發布。
package agile

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/linuxxunil/oh-my-jira/internal/issue"
	"github.com/linuxxunil/oh-my-jira/internal/jql"
	"github.com/linuxxunil/oh-my-jira/internal/perm"
	"github.com/linuxxunil/oh-my-jira/internal/search"
)

// Error 是可呈現給使用者的錯誤。
type Error struct {
	Code  string
	Count int
}

func (e *Error) Error() string { return e.Code }

var (
	ErrNotFound  = &Error{Code: "not_found"}
	ErrForbidden = &Error{Code: "forbidden"}
)

const (
	maxCards = 2000
	// 看板的完成欄只顯示最近解決的，避免累積所有歷史
	doneWindow = "-14d"
)

type Service struct {
	Pool   *pgxpool.Pool
	Issues *issue.Service
	Search *search.Service
}

type Column struct {
	Name      string  `json:"name"`
	StatusIDs []int64 `json:"statusIds"`
	WIPLimit  int     `json:"wipLimit"`
}

// QuickFilter 是看板上可開關的附加 JQL 條件。
type QuickFilter struct {
	Name string `json:"name"`
	Jql  string `json:"jql"`
}

type Board struct {
	ID         int64    `json:"id"`
	Name       string   `json:"name"`
	Type       string   `json:"type"`
	ProjectID  int64    `json:"projectId"`
	ProjectKey string   `json:"projectKey"`
	FilterID   int64    `json:"filterId"`
	Jql        string   `json:"jql"`
	Columns    []Column `json:"columns"`
	CanManage  bool     `json:"canManage"`
	// Swimlane 是 ""、"epic" 或 "assignee"。
	Swimlane     string        `json:"swimlane"`
	QuickFilters []QuickFilter `json:"quickFilters"`
}

type Sprint struct {
	ID      int64      `json:"id"`
	BoardID int64      `json:"boardId"`
	Name    string     `json:"name"`
	Goal    string     `json:"goal"`
	State   string     `json:"state"`
	StartAt *time.Time `json:"startAt"`
	EndAt   *time.Time `json:"endAt"`
}

// Card 是看板與 backlog 上的一張 issue。
type Card struct {
	ID                int64   `json:"id"`
	Key               string  `json:"key"`
	Summary           string  `json:"summary"`
	TypeName          string  `json:"typeName"`
	StatusID          int64   `json:"statusId"`
	StatusName        string  `json:"statusName"`
	StatusCategory    string  `json:"statusCategory"`
	PriorityName      *string `json:"priorityName"`
	AssigneeName      *string `json:"assigneeName"`
	RemainingEstimate *int    `json:"remainingEstimate"`
	SprintID          *int64  `json:"sprintId"`
	AssigneeID        *int64  `json:"assigneeId"`
	EpicID            *int64  `json:"epicId"`
	EpicName          *string `json:"epicName"`
}

const selectBoard = `SELECT b.id, b.name, b.type, b.project_id, p.key, b.filter_id, f.jql, b.columns, b.swimlane, b.quick_filters
	FROM boards b JOIN projects p ON p.id=b.project_id JOIN filters f ON f.id=b.filter_id`

func scanBoard(a issue.Actor, row pgx.Row) (Board, error) {
	var b Board
	err := row.Scan(&b.ID, &b.Name, &b.Type, &b.ProjectID, &b.ProjectKey, &b.FilterID, &b.Jql, &b.Columns, &b.Swimlane, &b.QuickFilters)
	b.CanManage = a.Perms.Can(b.ProjectID, perm.ManageSprints)
	return b, err
}

// List 回傳使用者可瀏覽專案的看板。
func (s *Service) List(ctx context.Context, a issue.Actor) ([]Board, error) {
	rows, err := s.Pool.Query(ctx, selectBoard+` ORDER BY b.name, b.id`)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Board, error) { return scanBoard(a, r) })
	return slices.DeleteFunc(all, func(b Board) bool { return !a.Perms.Can(b.ProjectID, perm.Browse) }), err
}

// Get 取得看板；manage 要求 sprint 管理權限。
func (s *Service) Get(ctx context.Context, a issue.Actor, id int64, manage bool) (Board, error) {
	b, err := scanBoard(a, s.Pool.QueryRow(ctx, selectBoard+` WHERE b.id=$1`, id))
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !a.Perms.Can(b.ProjectID, perm.Browse)) {
		return b, ErrNotFound
	}
	if err == nil && manage && !b.CanManage {
		return b, ErrForbidden
	}
	return b, err
}

type CreateInput struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	ProjectKey string `json:"projectKey"`
	// FilterID 省略時建立「此專案全部議題」的篩選器並分享給專案。
	FilterID *int64 `json:"filterId"`
}

func (s *Service) Create(ctx context.Context, a issue.Actor, in CreateInput) (int64, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return 0, &Error{Code: "required"}
	}
	if in.Type != "scrum" && in.Type != "kanban" {
		return 0, &Error{Code: "invalid_value"}
	}
	var projectID int64
	err := s.Pool.QueryRow(ctx, `SELECT id FROM projects WHERE key=upper($1)`, in.ProjectKey).Scan(&projectID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !a.Perms.Can(projectID, perm.Browse)) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	if !a.Perms.Can(projectID, perm.ManageSprints) {
		return 0, ErrForbidden
	}
	var id int64
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var filterID int64
		if in.FilterID != nil {
			// 只能用自己的或分享給所有人的篩選器
			if err := tx.QueryRow(ctx, `SELECT id FROM filters WHERE id=$1 AND (owner_id=$2 OR shared_all)`, *in.FilterID, a.User.ID).Scan(&filterID); err != nil {
				return &Error{Code: "invalid_value"}
			}
		} else {
			query := "project = " + strings.ToUpper(in.ProjectKey)
			// 名稱已被使用就加序號，絕不改寫既有篩選器
			name := in.Name + "（看板）"
			for n := 2; ; n++ {
				err := tx.QueryRow(ctx, `INSERT INTO filters (owner_id, name, jql) VALUES ($1, $2, $3)
					ON CONFLICT (owner_id, name) DO NOTHING RETURNING id`, a.User.ID, name, query).Scan(&filterID)
				if err == nil {
					break
				}
				if !errors.Is(err, pgx.ErrNoRows) || n > 100 {
					return err
				}
				name = in.Name + "（看板 " + strconv.Itoa(n) + "）"
			}
			if _, err := tx.Exec(ctx, `INSERT INTO filter_shares (filter_id, project_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, filterID, projectID); err != nil {
				return err
			}
		}
		// 預設三欄，依狀態分類
		rows, err := tx.Query(ctx, `SELECT category, id FROM statuses ORDER BY id`)
		if err != nil {
			return err
		}
		byCategory := map[string][]int64{}
		var category string
		var status int64
		if _, err := pgx.ForEachRow(rows, []any{&category, &status}, func() error {
			byCategory[category] = append(byCategory[category], status)
			return nil
		}); err != nil {
			return err
		}
		columns := []Column{{Name: "待辦", StatusIDs: byCategory["todo"]}, {Name: "進行中", StatusIDs: byCategory["doing"]}, {Name: "完成", StatusIDs: byCategory["done"]}}
		return tx.QueryRow(ctx, `INSERT INTO boards (name, type, project_id, filter_id, columns) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
			in.Name, in.Type, projectID, filterID, columns).Scan(&id)
	})
	return id, err
}

type UpdateInput struct {
	Name         string        `json:"name"`
	Columns      []Column      `json:"columns"`
	Swimlane     string        `json:"swimlane"`
	QuickFilters []QuickFilter `json:"quickFilters"`
}

// Update 修改看板設定。一個狀態只能屬於一欄。
func (s *Service) Update(ctx context.Context, a issue.Actor, id int64, in UpdateInput) error {
	if _, err := s.Get(ctx, a, id, true); err != nil {
		return err
	}
	name, columns := strings.TrimSpace(in.Name), in.Columns
	if name == "" || len(columns) == 0 || len(columns) > 20 {
		return &Error{Code: "required"}
	}
	seen := map[int64]bool{}
	for i, c := range columns {
		if strings.TrimSpace(c.Name) == "" || c.WIPLimit < 0 {
			return &Error{Code: "invalid_value"}
		}
		if c.StatusIDs == nil {
			columns[i].StatusIDs = []int64{}
		}
		for _, st := range c.StatusIDs {
			if seen[st] {
				return &Error{Code: "status_in_two_columns"}
			}
			seen[st] = true
		}
	}
	if in.Swimlane != "" && in.Swimlane != "epic" && in.Swimlane != "assignee" {
		return &Error{Code: "invalid_value"}
	}
	if in.QuickFilters == nil {
		in.QuickFilters = []QuickFilter{}
	}
	for _, f := range in.QuickFilters {
		if strings.TrimSpace(f.Name) == "" || len(in.QuickFilters) > 20 {
			return &Error{Code: "invalid_value"}
		}
		q, err := jql.Parse(f.Jql)
		if err != nil {
			return err
		}
		if q.Where == nil {
			return &Error{Code: "invalid_value"}
		}
	}
	_, err := s.Pool.Exec(ctx, `UPDATE boards SET name=$2, columns=$3, swimlane=$4, quick_filters=$5 WHERE id=$1`, id, name, columns, in.Swimlane, in.QuickFilters)
	return err
}

func (s *Service) Delete(ctx context.Context, a issue.Actor, id int64) error {
	if _, err := s.Get(ctx, a, id, true); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		// 必須在刪除 sprint 之前移出議題：級聯刪除途中觸發器無法再寫入該 sprint 的事件
		if _, err := tx.Exec(ctx, `INSERT INTO changes (issue_id, actor_id, source, items)
			SELECT i.id, $2, $3, jsonb_build_array(jsonb_build_object('field','sprint','from',s.id,'to',NULL,'fromText',s.name,'toText',''))
			FROM issues i JOIN sprints s ON s.id=i.sprint_id WHERE s.board_id=$1`, id, a.User.ID, a.Source); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE issues SET sprint_id=NULL, updated_at=now() WHERE sprint_id IN (SELECT id FROM sprints WHERE board_id=$1)`, id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM boards WHERE id=$1`, id)
		return err
	})
}

// candidates 回傳看板篩選器中符合附加條件的 issue ID（依排序鍵）。
func (s *Service) candidates(ctx context.Context, a issue.Actor, b Board, extra jql.Expr, within []int64) ([]int64, bool, error) {
	if s.Search == nil {
		return nil, false, search.ErrUnavailable
	}
	q, err := jql.Parse(b.Jql)
	if err != nil {
		return nil, false, err
	}
	var where jql.And
	if q.Where != nil {
		where = append(where, q.Where)
	}
	if extra != nil {
		where = append(where, extra)
	}
	query := jql.Query{Order: []jql.Order{{Field: "rank"}}}
	if len(where) > 0 {
		query.Where = where
	}
	var ids []int64
	cursor := ""
	for {
		page, err := s.Search.Run(ctx, a, query, cursor, 1000, within)
		if err != nil {
			return nil, false, err
		}
		ids = append(ids, page.IDs...)
		cursor = page.Next
		if cursor == "" {
			return ids, false, nil
		}
		if len(ids) >= maxCards {
			return ids[:maxCards], true, nil
		}
	}
}

// cards 由資料庫讀取最新內容（索引只決定有哪些 issue），依排序鍵排列。
func (s *Service) cards(ctx context.Context, a issue.Actor, ids []int64) ([]Card, error) {
	projects, all := a.Perms.Projects(perm.Browse)
	if projects == nil {
		projects = []int64{}
	}
	rows, err := s.Pool.Query(ctx, `SELECT i.id, i.key, CASE WHEN i.restricted THEN '' ELSE i.summary END, t.name, i.status_id, st.name, st.category,
		p.name, u.display_name, i.remaining_estimate, i.sprint_id, i.assignee_id, e.id, CASE WHEN e.restricted THEN e.key ELSE e.summary END
		FROM issues i JOIN issue_types t ON t.id=i.type_id JOIN statuses st ON st.id=i.status_id
		LEFT JOIN priorities p ON p.id=i.priority_id LEFT JOIN users u ON u.id=i.assignee_id
		LEFT JOIN issues e ON e.id=i.epic_id AND NOT e.voided AND ($2 OR e.project_id = ANY($3))
		WHERE i.id = ANY($1) AND NOT i.voided ORDER BY i.rank, i.id`, ids, all, projects)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Card])
}

func clause(field string, op jql.Op, value string) jql.Clause {
	return jql.Clause{Field: field, Op: op, Values: []jql.Value{{Text: value, Quoted: true}}}
}

var recent = jql.Or{jql.Clause{Field: "resolution", Op: jql.IsEmpty}, clause("resolved", jql.Ge, doneWindow)}

type View struct {
	Board     Board   `json:"board"`
	Sprint    *Sprint `json:"sprint"`
	Cards     []Card  `json:"cards"`
	Truncated bool    `json:"truncated"`
}

func (s *Service) sprints(ctx context.Context, board int64, states ...string) ([]Sprint, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id, board_id, name, goal, state, start_at, end_at FROM sprints
		WHERE board_id=$1 AND state = ANY($2) ORDER BY CASE state WHEN 'active' THEN 0 WHEN 'future' THEN 1 ELSE 2 END, id`, board, states)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Sprint])
}

func (s *Service) sprintIssues(ctx context.Context, sprints []Sprint) ([]int64, error) {
	ids := []int64{}
	for _, sp := range sprints {
		ids = append(ids, sp.ID)
	}
	rows, err := s.Pool.Query(ctx, `SELECT id FROM issues WHERE sprint_id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// View 回傳看板目前的卡片：Scrum 為進行中的 sprint，Kanban 為未解決與最近解決者。
func (s *Service) View(ctx context.Context, a issue.Actor, id int64, quick []int) (View, error) {
	v := View{Cards: []Card{}}
	b, err := s.Get(ctx, a, id, false)
	if err != nil {
		return v, err
	}
	v.Board = b
	var extra jql.And
	for _, n := range quick {
		if n < 0 || n >= len(b.QuickFilters) {
			continue
		}
		q, err := jql.Parse(b.QuickFilters[n].Jql)
		if err != nil {
			return v, err
		}
		extra = append(extra, q.Where)
	}
	var ids []int64
	if b.Type == "scrum" {
		active, err := s.sprints(ctx, b.ID, "active")
		if err != nil || len(active) == 0 {
			return v, err
		}
		v.Sprint = &active[0]
		within, err := s.sprintIssues(ctx, active)
		if err != nil || len(within) == 0 {
			return v, err
		}
		var where jql.Expr
		if len(extra) > 0 {
			where = extra
		}
		if ids, v.Truncated, err = s.candidates(ctx, a, b, where, within); err != nil {
			return v, err
		}
	} else if ids, v.Truncated, err = s.candidates(ctx, a, b, append(extra, recent), nil); err != nil {
		return v, err
	}
	v.Cards, err = s.cards(ctx, a, ids)
	return v, err
}

type SprintCards struct {
	Sprint Sprint `json:"sprint"`
	Cards  []Card `json:"cards"`
}

type Backlog struct {
	Board     Board         `json:"board"`
	Sprints   []SprintCards `json:"sprints"`
	Closed    []Sprint      `json:"closed"`
	Cards     []Card        `json:"cards"`
	Truncated bool          `json:"truncated"`
}

// Backlog 回傳進行中與未開始的 sprint，以及其餘未解決的 issue。
func (s *Service) Backlog(ctx context.Context, a issue.Actor, id int64) (Backlog, error) {
	out := Backlog{Sprints: []SprintCards{}, Cards: []Card{}}
	b, err := s.Get(ctx, a, id, false)
	if err != nil {
		return out, err
	}
	out.Board = b
	open, err := s.sprints(ctx, b.ID, "active", "future")
	if err != nil {
		return out, err
	}
	if out.Closed, err = s.sprints(ctx, b.ID, "closed"); err != nil {
		return out, err
	}
	inSprint := map[int64]bool{}
	var sprintCards []Card
	within, err := s.sprintIssues(ctx, open)
	if err != nil {
		return out, err
	}
	if len(within) > 0 {
		ids, _, err := s.candidates(ctx, a, b, nil, within)
		if err != nil {
			return out, err
		}
		if sprintCards, err = s.cards(ctx, a, ids); err != nil {
			return out, err
		}
		for _, c := range sprintCards {
			inSprint[c.ID] = true
		}
	}
	for _, sp := range open {
		group := SprintCards{Sprint: sp, Cards: []Card{}}
		for _, c := range sprintCards {
			if c.SprintID != nil && *c.SprintID == sp.ID {
				group.Cards = append(group.Cards, c)
			}
		}
		out.Sprints = append(out.Sprints, group)
	}
	ids, truncated, err := s.candidates(ctx, a, b, jql.Clause{Field: "resolution", Op: jql.IsEmpty}, nil)
	if err != nil {
		return out, err
	}
	out.Truncated = truncated
	cards, err := s.cards(ctx, a, slices.DeleteFunc(ids, func(id int64) bool { return inSprint[id] }))
	// 索引可能落後幾秒：是否完成、是否在 sprint 以資料庫為準
	out.Cards = slices.DeleteFunc(cards, func(c Card) bool {
		return c.StatusCategory == "done" || c.SprintID != nil && slices.ContainsFunc(open, func(sp Sprint) bool { return sp.ID == *c.SprintID })
	})
	return out, err
}

type SprintInput struct {
	Name    string     `json:"name"`
	Goal    string     `json:"goal"`
	StartAt *time.Time `json:"startAt"`
	EndAt   *time.Time `json:"endAt"`
}

func (s *Service) sprint(ctx context.Context, a issue.Actor, id int64) (Sprint, Board, error) {
	var sp Sprint
	err := s.Pool.QueryRow(ctx, `SELECT id, board_id, name, goal, state, start_at, end_at FROM sprints WHERE id=$1`, id).
		Scan(&sp.ID, &sp.BoardID, &sp.Name, &sp.Goal, &sp.State, &sp.StartAt, &sp.EndAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return sp, Board{}, ErrNotFound
	}
	if err != nil {
		return sp, Board{}, err
	}
	b, err := s.Get(ctx, a, sp.BoardID, true)
	return sp, b, err
}

func (s *Service) CreateSprint(ctx context.Context, a issue.Actor, boardID int64, in SprintInput) (int64, error) {
	b, err := s.Get(ctx, a, boardID, true)
	if err != nil {
		return 0, err
	}
	if b.Type != "scrum" {
		return 0, &Error{Code: "invalid_value"}
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		var n int
		if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM sprints WHERE board_id=$1`, boardID).Scan(&n); err != nil {
			return 0, err
		}
		in.Name = b.ProjectKey + " Sprint " + strconv.Itoa(n+1)
	}
	var id int64
	err = s.Pool.QueryRow(ctx, `INSERT INTO sprints (board_id, name, goal) VALUES ($1,$2,$3) RETURNING id`, boardID, in.Name, in.Goal).Scan(&id)
	return id, err
}

func (s *Service) UpdateSprint(ctx context.Context, a issue.Actor, id int64, in SprintInput) error {
	sp, _, err := s.sprint(ctx, a, id)
	if err != nil {
		return err
	}
	if sp.State == "closed" {
		return &Error{Code: "sprint_closed"}
	}
	if strings.TrimSpace(in.Name) == "" {
		return &Error{Code: "required"}
	}
	_, err = s.Pool.Exec(ctx, `UPDATE sprints SET name=$2, goal=$3, start_at=$4, end_at=$5 WHERE id=$1`, id, strings.TrimSpace(in.Name), in.Goal, in.StartAt, in.EndAt)
	return err
}

// Start 開始 sprint；同一看板同時只能有一個進行中。
func (s *Service) Start(ctx context.Context, a issue.Actor, id int64, start, end *time.Time) error {
	sp, _, err := s.sprint(ctx, a, id)
	if err != nil {
		return err
	}
	if sp.State != "future" {
		return &Error{Code: "sprint_not_future"}
	}
	if end == nil || (start != nil && !end.After(*start)) {
		return &Error{Code: "sprint_dates"}
	}
	var active bool
	if err := s.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM sprints WHERE board_id=$1 AND state='active')`, sp.BoardID).Scan(&active); err != nil {
		return err
	}
	if active {
		return &Error{Code: "sprint_already_active"}
	}
	_, err = s.Pool.Exec(ctx, `UPDATE sprints SET state='active', start_at=coalesce($2, now()), end_at=$3 WHERE id=$1`, id, start, end)
	return err
}

type CompleteInput struct {
	// MoveTo 是未完成 issue 的去向："backlog" 或另一個 sprint 的 ID。
	MoveTo json.RawMessage `json:"moveTo"`
}

// Complete 結束 sprint。有未完成的 issue 時必須指定去向。
func (s *Service) Complete(ctx context.Context, a issue.Actor, id int64, in CompleteInput) error {
	sp, _, err := s.sprint(ctx, a, id)
	if err != nil {
		return err
	}
	if sp.State != "active" {
		return &Error{Code: "sprint_not_active"}
	}
	rows, err := s.Pool.Query(ctx, `SELECT i.id FROM issues i JOIN statuses st ON st.id=i.status_id WHERE i.sprint_id=$1 AND st.category <> 'done' ORDER BY i.rank`, id)
	if err != nil {
		return err
	}
	unfinished, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	var target *int64
	if len(unfinished) > 0 {
		switch raw := string(in.MoveTo); {
		case raw == `"backlog"`:
		default:
			n, err := strconv.ParseInt(raw, 10, 64)
			if err != nil {
				return &Error{Code: "sprint_unfinished", Count: len(unfinished)}
			}
			next, _, err := s.sprint(ctx, a, n)
			if err != nil {
				return err
			}
			if next.ID == id || next.State == "closed" || next.BoardID != sp.BoardID {
				return &Error{Code: "invalid_value"}
			}
			target = &n
		}
	}
	// 完成時刻取在移走之前，burndown 才不會把移出算成完成
	var completed time.Time
	if err := s.Pool.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&completed); err != nil {
		return err
	}
	// 先移走未完成項目（需逐張有編輯權），全部成功才結束 sprint
	for _, issueID := range unfinished {
		if err := s.Issues.Reschedule(ctx, a, issueID, issue.Schedule{SetSprint: true, SprintID: target}); err != nil {
			return err
		}
	}
	_, err = s.Pool.Exec(ctx, `UPDATE sprints SET state='closed', completed_at=$2 WHERE id=$1`, id, completed)
	return err
}

// DeleteSprint 刪除尚未開始的 sprint，其中的 issue 回到 backlog。
func (s *Service) DeleteSprint(ctx context.Context, a issue.Actor, id int64) error {
	sp, _, err := s.sprint(ctx, a, id)
	if err != nil {
		return err
	}
	if sp.State != "future" {
		return &Error{Code: "sprint_not_future"}
	}
	ids, err := s.sprintIssues(ctx, []Sprint{sp})
	if err != nil {
		return err
	}
	for _, issueID := range ids {
		if err := s.Issues.Reschedule(ctx, a, issueID, issue.Schedule{SetSprint: true}); err != nil {
			return err
		}
	}
	_, err = s.Pool.Exec(ctx, `DELETE FROM sprints WHERE id=$1`, id)
	return err
}
