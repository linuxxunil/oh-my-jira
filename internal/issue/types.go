// Package issue 是 issue 與其附屬內容的唯一寫入路徑。
package issue

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/linuxxunil/oh-my-jira/internal/perm"
	"github.com/linuxxunil/oh-my-jira/internal/store"
)

var (
	ErrNotFound      = errors.New("not_found")
	ErrForbidden     = errors.New("forbidden")
	ErrAlreadyInHQ   = errors.New("already_in_hq")
	ErrReadOnlyIssue = errors.New("issue_read_only")
	ErrOwnVote       = errors.New("cannot_vote_own")
)

// FieldError 指出哪個欄位有問題。
type FieldError struct{ Code, Field string }

func (e *FieldError) Error() string { return e.Code + ":" + e.Field }

// ConflictError 表示欄位在使用者開啟後已被他人修改。
type ConflictError struct{ Current map[string]any }

func (e *ConflictError) Error() string { return "edit_conflict" }

// Actor 是執行操作的人與來源。
type Actor struct {
	User   store.User
	Perms  perm.Set
	Source string // user、import、sync
}

type Issue struct {
	ID                 int64          `json:"id"`
	ProjectID          int64          `json:"projectId"`
	ProjectKey         string         `json:"projectKey"`
	TypeID             int64          `json:"typeId"`
	TypeName           string         `json:"typeName"`
	TypeKind           string         `json:"typeKind"`
	Key                string         `json:"key"`
	Summary            string         `json:"summary"`
	Description        string         `json:"description"`
	Environment        string         `json:"environment"`
	StatusID           int64          `json:"statusId"`
	StatusName         string         `json:"statusName"`
	StatusCategory     string         `json:"statusCategory"`
	ResolutionID       *int64         `json:"resolutionId"`
	ResolutionName     *string        `json:"resolutionName"`
	PriorityID         *int64         `json:"priorityId"`
	PriorityName       *string        `json:"priorityName"`
	AssigneeID         *int64         `json:"assigneeId"`
	AssigneeName       *string        `json:"assigneeName"`
	ReporterID         *int64         `json:"reporterId"`
	ReporterName       *string        `json:"reporterName"`
	CreatorID          *int64         `json:"creatorId"`
	ParentID           *int64         `json:"parentId"`
	EpicID             *int64         `json:"epicId"`
	ParentLinkID       *int64         `json:"parentLinkId"`
	Labels             []string       `json:"labels"`
	Duedate            *string        `json:"duedate"`
	OriginalEstimate   *int           `json:"originalEstimate"`
	RemainingEstimate  *int           `json:"remainingEstimate"`
	TimeSpent          int            `json:"timeSpent"`
	Custom             map[string]any `json:"custom"`
	ComponentIDs       []int64        `json:"componentIds"`
	FixVersionIDs      []int64        `json:"fixVersionIds"`
	AffectedVersionIDs []int64        `json:"affectedVersionIds"`
	Rank               string         `json:"rank"`
	Version            int64          `json:"version"`
	Voided             bool           `json:"voided"`
	RefOnly            bool           `json:"refOnly"`
	Restricted         bool           `json:"restricted"`
	HQKey              *string        `json:"hqKey"`
	CreatedAt          time.Time      `json:"createdAt"`
	UpdatedAt          time.Time      `json:"updatedAt"`
	ResolvedAt         *time.Time     `json:"resolvedAt"`
}

const selectIssue = `SELECT i.id, i.project_id, p.key, i.type_id, t.name, t.kind, i.key, i.summary, i.description, i.environment,
 i.status_id, s.name, s.category, i.resolution_id, r.name, i.priority_id, pr.name,
 i.assignee_id, a.display_name, i.reporter_id, rp.display_name, i.creator_id, i.parent_id, i.epic_id, i.parent_link_id,
 i.labels, to_char(i.duedate,'YYYY-MM-DD'), i.original_estimate, i.remaining_estimate, i.time_spent, i.custom,
 ARRAY(SELECT component_id FROM issue_components c WHERE c.issue_id = i.id ORDER BY 1),
 ARRAY(SELECT version_id FROM issue_versions v WHERE v.issue_id = i.id AND v.kind = 'fix' ORDER BY 1),
 ARRAY(SELECT version_id FROM issue_versions v WHERE v.issue_id = i.id AND v.kind = 'affects' ORDER BY 1),
 i.rank, i.version, i.voided, i.ref_only, i.restricted, i.hq_key, i.created_at, i.updated_at, i.resolved_at
FROM issues i
JOIN projects p ON p.id = i.project_id JOIN issue_types t ON t.id = i.type_id JOIN statuses s ON s.id = i.status_id
LEFT JOIN resolutions r ON r.id = i.resolution_id LEFT JOIN priorities pr ON pr.id = i.priority_id
LEFT JOIN users a ON a.id = i.assignee_id LEFT JOIN users rp ON rp.id = i.reporter_id `

func scanIssue(row pgx.CollectableRow) (Issue, error) {
	var i Issue
	err := row.Scan(&i.ID, &i.ProjectID, &i.ProjectKey, &i.TypeID, &i.TypeName, &i.TypeKind, &i.Key, &i.Summary, &i.Description, &i.Environment,
		&i.StatusID, &i.StatusName, &i.StatusCategory, &i.ResolutionID, &i.ResolutionName, &i.PriorityID, &i.PriorityName,
		&i.AssigneeID, &i.AssigneeName, &i.ReporterID, &i.ReporterName, &i.CreatorID, &i.ParentID, &i.EpicID, &i.ParentLinkID,
		&i.Labels, &i.Duedate, &i.OriginalEstimate, &i.RemainingEstimate, &i.TimeSpent, &i.Custom,
		&i.ComponentIDs, &i.FixVersionIDs, &i.AffectedVersionIDs,
		&i.Rank, &i.Version, &i.Voided, &i.RefOnly, &i.Restricted, &i.HQKey, &i.CreatedAt, &i.UpdatedAt, &i.ResolvedAt)
	return i, err
}

// Query 依條件讀取 issue；where 是 SQL 片段（含 WHERE）。不做權限檢查。
func Query(ctx context.Context, db store.DBTX, where string, args ...any) ([]Issue, error) {
	rows, err := db.Query(ctx, selectIssue+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanIssue)
}

// ByIDs 依給定順序回傳 issue。
func ByIDs(ctx context.Context, db store.DBTX, ids []int64) ([]Issue, error) {
	list, err := Query(ctx, db, `WHERE i.id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	at := map[int64]int{}
	for n, id := range ids {
		at[id] = n
	}
	slices.SortFunc(list, func(a, b Issue) int { return at[a.ID] - at[b.ID] })
	return list, nil
}

func byID(ctx context.Context, db store.DBTX, id int64) (Issue, error) {
	list, err := Query(ctx, db, `WHERE i.id = $1`, id)
	if err != nil {
		return Issue{}, err
	}
	if len(list) == 0 {
		return Issue{}, ErrNotFound
	}
	return list[0], nil
}

// Find 依 key 或別名取得 issue 的 ID。
func Find(ctx context.Context, db store.DBTX, key string) (int64, error) {
	var id int64
	key = strings.ToUpper(strings.TrimSpace(key))
	err := db.QueryRow(ctx, `SELECT id FROM issues WHERE key = $1
		UNION ALL SELECT issue_id FROM issue_aliases WHERE alias = $1 LIMIT 1`, key).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

type Service struct {
	Pool  *pgxpool.Pool
	Files string // 附件根目錄
}

// Get 依 key 或別名取得 issue。沒有瀏覽權限時視為不存在。
func (s *Service) Get(ctx context.Context, a Actor, key string) (Issue, error) {
	id, err := Find(ctx, s.Pool, key)
	if err != nil {
		return Issue{}, err
	}
	i, err := byID(ctx, s.Pool, id)
	if err != nil {
		return i, err
	}
	if !a.Perms.Can(i.ProjectID, perm.Browse) {
		return Issue{}, ErrNotFound
	}
	return i, nil
}

// Item 是一筆欄位變更。
type Item struct {
	Field    string `json:"field"`
	From     any    `json:"from,omitempty"`
	To       any    `json:"to,omitempty"`
	FromText string `json:"fromText"`
	ToText   string `json:"toText"`
}

type Change struct {
	ID        int64     `json:"id"`
	ActorID   *int64    `json:"actorId"`
	ActorName *string   `json:"actorName"`
	Source    string    `json:"source"`
	At        time.Time `json:"at"`
	Items     []Item    `json:"items"`
}

func record(ctx context.Context, tx pgx.Tx, issueID int64, a Actor, items []Item) error {
	if len(items) == 0 {
		return nil
	}
	raw, err := json.Marshal(items)
	if err != nil {
		return err
	}
	var actor *int64
	if a.User.ID != 0 {
		actor = &a.User.ID
	}
	_, err = tx.Exec(ctx, `INSERT INTO changes (issue_id, actor_id, source, items) VALUES ($1,$2,$3,$4)`, issueID, actor, a.Source, raw)
	return err
}

// touch 更新 updated_at，連帶遞增版本並寫入索引 outbox。
func touch(ctx context.Context, tx pgx.Tx, issueID int64) error {
	_, err := tx.Exec(ctx, `UPDATE issues SET updated_at = now() WHERE id = $1`, issueID)
	return err
}

// History 回傳變更歷史。
func (s *Service) History(ctx context.Context, a Actor, issueID int64) ([]Change, error) {
	rows, err := s.Pool.Query(ctx, `SELECT c.id, c.actor_id, u.display_name, c.source, c.at, c.items
		FROM changes c LEFT JOIN users u ON u.id = c.actor_id WHERE c.issue_id = $1 ORDER BY c.id`, issueID)
	if err != nil {
		return nil, err
	}
	changes, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Change, error) {
		var c Change
		err := r.Scan(&c.ID, &c.ActorID, &c.ActorName, &c.Source, &c.At, &c.Items)
		return c, err
	})
	if err != nil {
		return nil, err
	}
	return changes, s.hideKeys(ctx, a, changes)
}

// 歷史中內容是其他 issue 編號的欄位。
// 後四個是總部匯入的歷史使用的欄位名稱
var issueRefFields = []string{"link", "epicId", "parentId", "parentLinkId", "Link", "Epic Link", "Parent Link", "Parent", "Epic Child"}

// hideKeys 把歷史中無權瀏覽的 issue 編號遮掉（唯讀參照本來就看得到）。
func (s *Service) hideKeys(ctx context.Context, a Actor, changes []Change) error {
	allowed, admin := a.Perms.Projects(perm.Browse)
	if admin {
		return nil
	}
	// 編號是文字的最後一段（連結為「關係 編號」）
	var refs []*string
	var keys []string
	for i := range changes {
		for j := range changes[i].Items {
			item := &changes[i].Items[j]
			if !slices.Contains(issueRefFields, item.Field) {
				continue
			}
			for _, text := range []*string{&item.FromText, &item.ToText} {
				if *text != "" {
					refs = append(refs, text)
					keys = append(keys, (*text)[strings.LastIndexByte(*text, ' ')+1:])
				}
			}
		}
	}
	if len(refs) == 0 {
		return nil
	}
	rows, err := s.Pool.Query(ctx, `SELECT k.key FROM (
		SELECT key, id FROM issues WHERE key = ANY($1)
		UNION ALL SELECT alias, issue_id FROM issue_aliases WHERE alias = ANY($1)) k
		JOIN issues i ON i.id = k.id WHERE NOT i.ref_only AND NOT i.project_id = ANY($2)`, keys, allowed)
	if err != nil {
		return err
	}
	hidden, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for n, text := range refs {
		if slices.Contains(hidden, keys[n]) {
			*text = strings.TrimSuffix(*text, keys[n]) + "***"
		}
	}
	return nil
}

func isDuplicate(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

// editable 取得並鎖定 issue，檢查權限與唯讀狀態。
func editable(ctx context.Context, tx pgx.Tx, a Actor, id int64, need perm.Permission) (Issue, error) {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM issues WHERE id = $1 FOR UPDATE`, id); err != nil {
		return Issue{}, err
	}
	i, err := byID(ctx, tx, id)
	if err != nil {
		return i, err
	}
	if !a.Perms.Can(i.ProjectID, perm.Browse) {
		return i, ErrNotFound
	}
	if !a.Perms.Can(i.ProjectID, need) {
		return i, ErrForbidden
	}
	if i.RefOnly {
		return i, ErrReadOnlyIssue
	}
	return i, nil
}
