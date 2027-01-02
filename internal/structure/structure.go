// Package structure 提供多個獨立的 issue 樹：手動節點、自動產生器、權限與復原。
package structure

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/linuxxunil/oh-my-jira/internal/issue"
	"github.com/linuxxunil/oh-my-jira/internal/jql"
	"github.com/linuxxunil/oh-my-jira/internal/perm"
	"github.com/linuxxunil/oh-my-jira/internal/rank"
	"github.com/linuxxunil/oh-my-jira/internal/search"
	"github.com/linuxxunil/oh-my-jira/internal/store"
)

// Error 是可呈現給使用者的錯誤。
type Error struct{ Code string }

func (e *Error) Error() string { return e.Code }

var (
	ErrNotFound  = &Error{"not_found"}
	ErrForbidden = &Error{"forbidden"}
)

type Service struct {
	Pool   *pgxpool.Pool
	Issues *issue.Service
	Search *search.Service // nil 時查詢型產生器回報搜尋不可用
}

// Level 是對 structure 的權限。
type Level int

const (
	None Level = iota
	View
	Edit
	Admin
)

var levelNames = []string{"none", "view", "edit", "admin"}

func (l Level) String() string { return levelNames[l] }

func parseLevel(s string) Level { return Level(max(slices.Index(levelNames, s), 0)) }

type Grant struct {
	UserID  *int64 `json:"userId"`
	GroupID *int64 `json:"groupId"`
	Level   string `json:"level"`
}

type Structure struct {
	ID            int64   `json:"id"`
	Name          string  `json:"name"`
	Description   string  `json:"description"`
	OwnerID       int64   `json:"ownerId"`
	EveryoneLevel string  `json:"everyoneLevel"`
	Level         string  `json:"level"` // 目前使用者的權限
	Grants        []Grant `json:"grants"`
}

const selectStructure = `SELECT s.id, s.name, s.description, s.owner_id, s.everyone_level,
	CASE WHEN $2 OR s.owner_id = $1 THEN 'admin' ELSE (
		SELECT (ARRAY['none','view','edit','admin'])[max(array_position(ARRAY['none','view','edit','admin'], l))]
		FROM (SELECT s.everyone_level AS l UNION ALL SELECT g.level FROM structure_grants g WHERE g.structure_id = s.id
			AND (g.user_id = $1 OR g.group_id IN (SELECT group_id FROM group_members WHERE user_id = $1))) x) END
	FROM structures s`

func scanStructure(row pgx.Row) (Structure, error) {
	s := Structure{Grants: []Grant{}}
	err := row.Scan(&s.ID, &s.Name, &s.Description, &s.OwnerID, &s.EveryoneLevel, &s.Level)
	return s, err
}

// List 回傳使用者可檢視的 structure。
func (s *Service) List(ctx context.Context, a issue.Actor) ([]Structure, error) {
	rows, err := s.Pool.Query(ctx, selectStructure+` ORDER BY s.name, s.id`, a.User.ID, a.User.IsAdmin)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Structure, error) { return scanStructure(r) })
	return slices.DeleteFunc(all, func(x Structure) bool { return x.Level == "none" }), err
}

// Get 取得單一 structure，沒有所需權限時回錯誤（無檢視權視同不存在）。
func (s *Service) Get(ctx context.Context, db store.DBTX, a issue.Actor, id int64, need Level) (Structure, error) {
	st, err := scanStructure(db.QueryRow(ctx, selectStructure+` WHERE s.id = $3`, a.User.ID, a.User.IsAdmin, id))
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && st.Level == "none") {
		return st, ErrNotFound
	}
	if err != nil {
		return st, err
	}
	if parseLevel(st.Level) < need {
		return st, ErrForbidden
	}
	rows, err := db.Query(ctx, `SELECT user_id, group_id, level FROM structure_grants WHERE structure_id=$1 ORDER BY user_id, group_id`, id)
	if err != nil {
		return st, err
	}
	st.Grants, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Grant])
	return st, err
}

type SaveInput struct {
	Name          string  `json:"name"`
	Description   string  `json:"description"`
	EveryoneLevel string  `json:"everyoneLevel"`
	Grants        []Grant `json:"grants"`
}

// Save 建立（id=0）或更新 structure 的基本資料與權限。
func (s *Service) Save(ctx context.Context, a issue.Actor, id int64, in SaveInput) (int64, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return 0, &Error{"required"}
	}
	if in.EveryoneLevel == "" {
		in.EveryoneLevel = "none"
	}
	if !slices.Contains(levelNames[:3], in.EveryoneLevel) {
		return 0, &Error{"invalid_value"}
	}
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if id == 0 {
			if err := tx.QueryRow(ctx, `INSERT INTO structures (name, description, owner_id, everyone_level) VALUES ($1,$2,$3,$4) RETURNING id`,
				in.Name, in.Description, a.User.ID, in.EveryoneLevel).Scan(&id); err != nil {
				return err
			}
		} else {
			if _, err := s.Get(ctx, tx, a, id, Admin); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE structures SET name=$2, description=$3, everyone_level=$4 WHERE id=$1`, id, in.Name, in.Description, in.EveryoneLevel); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM structure_grants WHERE structure_id=$1`, id); err != nil {
				return err
			}
		}
		for _, g := range in.Grants {
			if parseLevel(g.Level) == None || (g.UserID == nil) == (g.GroupID == nil) {
				return &Error{"invalid_value"}
			}
			if _, err := tx.Exec(ctx, `INSERT INTO structure_grants VALUES ($1,$2,$3,$4)`, id, g.UserID, g.GroupID, g.Level); err != nil {
				return err
			}
		}
		return nil
	})
	return id, err
}

func (s *Service) Remove(ctx context.Context, a issue.Actor, id int64) error {
	if _, err := s.Get(ctx, s.Pool, a, id, Admin); err != nil {
		return err
	}
	_, err := s.Pool.Exec(ctx, `DELETE FROM structures WHERE id=$1`, id)
	return err
}

// Config 是產生器的設定。
type Config struct {
	Jql       string   `json:"jql,omitempty"`       // insert、filter
	Relations []string `json:"relations,omitempty"` // extend：subtask、epic、parentLink、link:<類型 ID>
	Depth     int      `json:"depth,omitempty"`     // extend，預設 10
	Field     string   `json:"field,omitempty"`     // group、sort
	Desc      bool     `json:"desc,omitempty"`      // sort
}

var (
	groupFields = []string{"status", "assignee", "priority", "type", "project"}
	sortFields  = []string{"key", "summary", "priority", "status", "assignee", "duedate", "updated", "created"}
)

func validate(kind string, c Config) error {
	bad := &Error{"invalid_generator"}
	switch kind {
	case "folder", "issue":
		return nil
	case "insert", "filter":
		if _, err := jql.Parse(c.Jql); err != nil {
			return err
		}
		if strings.TrimSpace(c.Jql) == "" {
			return bad
		}
	case "extend":
		if len(c.Relations) == 0 || c.Depth < 0 || c.Depth > 20 {
			return bad
		}
		for _, r := range c.Relations {
			if r != "subtask" && r != "epic" && r != "parentLink" && linkTypeID(r) == 0 {
				return bad
			}
		}
	case "group":
		if !slices.Contains(groupFields, c.Field) {
			return bad
		}
	case "sort":
		if !slices.Contains(sortFields, c.Field) {
			return bad
		}
	default:
		return bad
	}
	return nil
}

// Node 是儲存的節點。
type Node struct {
	ID          int64           `json:"id"`
	StructureID int64           `json:"structureId"`
	ParentID    *int64          `json:"parentId"`
	Position    string          `json:"position"`
	Kind        string          `json:"kind"`
	IssueID     *int64          `json:"issueId"`
	Title       string          `json:"title"`
	Config      json.RawMessage `json:"config"`
}

func loadNodes(ctx context.Context, db store.DBTX, structureID int64) ([]Node, error) {
	rows, err := db.Query(ctx, `SELECT id, structure_id, parent_id, position, kind, issue_id, title, config
		FROM structure_nodes WHERE structure_id=$1 ORDER BY position, id`, structureID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Node])
}

// undo 描述如何反轉一次操作。
type undo struct {
	Delete  []int64 `json:"delete,omitempty"`  // 移除新增的節點
	Restore []Node  `json:"restore,omitempty"` // 放回移除的節點
	Update  []Node  `json:"update,omitempty"`  // 還原位置或內容
}

// change 在鎖住 structure 的交易中執行一次可復原的操作。
func (s *Service) change(ctx context.Context, a issue.Actor, id int64, fn func(tx pgx.Tx, nodes []Node) (op, summary string, u undo, err error)) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := s.Get(ctx, tx, a, id, Edit); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM structures WHERE id=$1 FOR UPDATE`, id); err != nil {
			return err
		}
		nodes, err := loadNodes(ctx, tx, id)
		if err != nil {
			return err
		}
		op, summary, u, err := fn(tx, nodes)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO structure_history (structure_id, actor_id, op, summary, undo) VALUES ($1,$2,$3,$4,$5)`,
			id, a.User.ID, op, summary, u)
		return err
	})
}

func find(nodes []Node, id int64) (Node, bool) {
	i := slices.IndexFunc(nodes, func(n Node) bool { return n.ID == id })
	if i < 0 {
		return Node{}, false
	}
	return nodes[i], true
}

func sameParent(a, b *int64) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

// positionAt 回傳插在 parent 底下、after 之後的排序鍵；after 為 nil 表示最前，toEnd 表示最後。skip 是正在移動的節點。
func positionAt(nodes []Node, parent, after *int64, toEnd bool, skip int64) (string, error) {
	var siblings []Node
	for _, n := range nodes {
		if sameParent(n.ParentID, parent) && n.ID != skip {
			siblings = append(siblings, n)
		}
	}
	at := 0
	switch {
	case toEnd:
		at = len(siblings)
	case after != nil:
		i := slices.IndexFunc(siblings, func(n Node) bool { return n.ID == *after })
		if i < 0 {
			return "", &Error{"invalid_value"}
		}
		at = i + 1
	}
	var a, b string
	if at > 0 {
		a = siblings[at-1].Position
	}
	if at < len(siblings) {
		b = siblings[at].Position
	}
	return rank.Between(a, b), nil
}

type AddInput struct {
	ParentID *int64 `json:"parentId"`
	AfterID  *int64 `json:"afterId"`
	First    bool   `json:"first"` // 插在最前；否則無 afterId 時放最後
	Kind     string `json:"kind"`
	IssueKey string `json:"issueKey"`
	Title    string `json:"title"`
	Config   Config `json:"config"`
}

func checkContainer(nodes []Node, parent *int64) error {
	if parent == nil {
		return nil
	}
	p, ok := find(nodes, *parent)
	if !ok || (p.Kind != "issue" && p.Kind != "folder") {
		return &Error{"invalid_value"}
	}
	return nil
}

// Add 新增手動節點或產生器。
func (s *Service) Add(ctx context.Context, a issue.Actor, structureID int64, in AddInput) (int64, error) {
	if err := validate(in.Kind, in.Config); err != nil {
		return 0, err
	}
	var id int64
	err := s.change(ctx, a, structureID, func(tx pgx.Tx, nodes []Node) (string, string, undo, error) {
		if err := checkContainer(nodes, in.ParentID); err != nil {
			return "", "", undo{}, err
		}
		var issueID *int64
		summary := in.Title
		switch in.Kind {
		case "issue":
			i, err := s.Issues.Get(ctx, a, in.IssueKey)
			if err != nil {
				return "", "", undo{}, err
			}
			issueID, summary = &i.ID, i.Key
		case "folder":
			if strings.TrimSpace(in.Title) == "" {
				return "", "", undo{}, &Error{"required"}
			}
		default:
			summary = in.Kind
		}
		position, err := positionAt(nodes, in.ParentID, in.AfterID, in.AfterID == nil && !in.First, 0)
		if err != nil {
			return "", "", undo{}, err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO structure_nodes (structure_id, parent_id, position, kind, issue_id, title, config)
			VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, structureID, in.ParentID, position, in.Kind, issueID, strings.TrimSpace(in.Title), in.Config).Scan(&id); err != nil {
			return "", "", undo{}, err
		}
		return "add", summary, undo{Delete: []int64{id}}, nil
	})
	return id, err
}

// Edit 修改資料夾名稱或產生器設定。
func (s *Service) Edit(ctx context.Context, a issue.Actor, structureID, nodeID int64, title string, config Config) error {
	return s.change(ctx, a, structureID, func(tx pgx.Tx, nodes []Node) (string, string, undo, error) {
		n, ok := find(nodes, nodeID)
		if !ok || n.Kind == "issue" {
			return "", "", undo{}, ErrNotFound
		}
		if err := validate(n.Kind, config); err != nil {
			return "", "", undo{}, err
		}
		if n.Kind == "folder" && strings.TrimSpace(title) == "" {
			return "", "", undo{}, &Error{"required"}
		}
		_, err := tx.Exec(ctx, `UPDATE structure_nodes SET title=$2, config=$3 WHERE id=$1`, nodeID, strings.TrimSpace(title), config)
		return "edit", n.Kind + " " + n.Title, undo{Update: []Node{n}}, err
	})
}

// MoveNode 移動手動節點（含子樹）。不改變任何原生關係。
func (s *Service) MoveNode(ctx context.Context, a issue.Actor, structureID, nodeID int64, parent, after *int64, toEnd bool) error {
	return s.change(ctx, a, structureID, func(tx pgx.Tx, nodes []Node) (string, string, undo, error) {
		n, ok := find(nodes, nodeID)
		if !ok {
			return "", "", undo{}, ErrNotFound
		}
		if err := checkContainer(nodes, parent); err != nil {
			return "", "", undo{}, err
		}
		for p := parent; p != nil; {
			if *p == nodeID {
				return "", "", undo{}, &Error{"hierarchy_cycle"}
			}
			next, _ := find(nodes, *p)
			p = next.ParentID
		}
		position, err := positionAt(nodes, parent, after, toEnd, nodeID)
		if err != nil {
			return "", "", undo{}, err
		}
		_, err = tx.Exec(ctx, `UPDATE structure_nodes SET parent_id=$2, position=$3 WHERE id=$1`, nodeID, parent, position)
		return "move", n.Kind + " " + n.Title, undo{Update: []Node{n}}, err
	})
}

// RemoveNode 移除節點與其子樹（不刪除任何 issue）。
func (s *Service) RemoveNode(ctx context.Context, a issue.Actor, structureID, nodeID int64) error {
	return s.change(ctx, a, structureID, func(tx pgx.Tx, nodes []Node) (string, string, undo, error) {
		root, ok := find(nodes, nodeID)
		if !ok {
			return "", "", undo{}, ErrNotFound
		}
		removed := []Node{root}
		for i := 0; i < len(removed); i++ {
			for _, n := range nodes {
				if n.ParentID != nil && *n.ParentID == removed[i].ID {
					removed = append(removed, n)
				}
			}
		}
		_, err := tx.Exec(ctx, `DELETE FROM structure_nodes WHERE id=$1`, nodeID)
		return "remove", root.Kind + " " + root.Title, undo{Restore: removed}, err
	})
}

type HistoryEntry struct {
	ID      int64  `json:"id"`
	Actor   string `json:"actor"`
	At      string `json:"at"`
	Op      string `json:"op"`
	Summary string `json:"summary"`
	Undone  bool   `json:"undone"`
}

func (s *Service) History(ctx context.Context, a issue.Actor, id int64) ([]HistoryEntry, error) {
	if _, err := s.Get(ctx, s.Pool, a, id, View); err != nil {
		return nil, err
	}
	// 無權瀏覽的 issue 不在歷史中洩漏編號
	rows, err := s.Pool.Query(ctx, `SELECT h.id, u.display_name, to_char(h.at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), h.op, h.summary, h.undone_at IS NOT NULL
		FROM structure_history h JOIN users u ON u.id=h.actor_id WHERE h.structure_id=$1 ORDER BY h.id DESC LIMIT 100`, id)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[HistoryEntry])
	if err != nil {
		return nil, err
	}
	allowed, admin := a.Perms.Projects(perm.Browse)
	if !admin {
		rows, err := s.Pool.Query(ctx, `SELECT key FROM projects WHERE NOT id = ANY($1)`, allowed)
		if err != nil {
			return nil, err
		}
		hidden, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return nil, err
		}
		for i := range list {
			for _, key := range hidden {
				if strings.HasPrefix(list[i].Summary, key+"-") {
					list[i].Summary = ""
				}
			}
		}
	}
	return list, nil
}

// Undo 反轉最近一次尚未復原的操作。
func (s *Service) Undo(ctx context.Context, a issue.Actor, structureID int64) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := s.Get(ctx, tx, a, structureID, Edit); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM structures WHERE id=$1 FOR UPDATE`, structureID); err != nil {
			return err
		}
		var id int64
		var u undo
		err := tx.QueryRow(ctx, `SELECT id, undo FROM structure_history WHERE structure_id=$1 AND undone_at IS NULL ORDER BY id DESC LIMIT 1`, structureID).Scan(&id, &u)
		if errors.Is(err, pgx.ErrNoRows) {
			return &Error{"nothing_to_undo"}
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM structure_nodes WHERE structure_id=$1 AND id=ANY($2)`, structureID, u.Delete); err != nil {
			return err
		}
		for _, n := range u.Restore {
			if _, err := tx.Exec(ctx, `INSERT INTO structure_nodes (id, structure_id, parent_id, position, kind, issue_id, title, config) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
				n.ID, structureID, n.ParentID, n.Position, n.Kind, n.IssueID, n.Title, n.Config); err != nil {
				return err
			}
		}
		for _, n := range u.Update {
			if _, err := tx.Exec(ctx, `UPDATE structure_nodes SET parent_id=$3, position=$4, title=$5, config=$6 WHERE structure_id=$1 AND id=$2`,
				structureID, n.ID, n.ParentID, n.Position, n.Title, n.Config); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE structure_history SET undone_at=now() WHERE id=$1`, id)
		return err
	})
}

func linkTypeID(relation string) int64 {
	rest, ok := strings.CutPrefix(relation, "link:")
	if !ok {
		return 0
	}
	var id int64
	for _, r := range rest {
		if r < '0' || r > '9' || id > 1e15 {
			return 0
		}
		id = id*10 + int64(r-'0')
	}
	return id
}
