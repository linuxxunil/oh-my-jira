// Package workflow 是資料驅動的狀態流程。條件、驗證器與後置動作只有固定的內建類型，不執行腳本。
package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/linuxxunil/oh-my-jira/internal/store"
)

type Condition struct {
	All []Condition `json:"all,omitempty"`
	Any []Condition `json:"any,omitempty"`
	// Type：role、group、assignee、reporter、permission、subtasks_done
	Type       string `json:"type,omitempty"`
	RoleID     int64  `json:"roleId,omitempty"`
	GroupID    int64  `json:"groupId,omitempty"`
	Permission string `json:"permission,omitempty"`
}

// Validator 類型：field_required、comment_required、subtasks_done。
type Validator struct {
	Type  string `json:"type"`
	Field string `json:"field,omitempty"`
}

// PostFunction 類型：set_resolution、clear_resolution、assign_to_current、assign_to_reporter、unassign、set_field。
type PostFunction struct {
	Type         string          `json:"type"`
	ResolutionID int64           `json:"resolutionId,omitempty"`
	Field        string          `json:"field,omitempty"`
	Value        json.RawMessage `json:"value,omitempty"`
}

type ScreenField struct {
	Field    string `json:"field"`
	Required bool   `json:"required,omitempty"`
}

type Transition struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// From 為空代表全域轉換。
	From          []int64        `json:"from"`
	To            int64          `json:"to"`
	Condition     *Condition     `json:"condition,omitempty"`
	Screen        []ScreenField  `json:"screen,omitempty"`
	Validators    []Validator    `json:"validators,omitempty"`
	PostFunctions []PostFunction `json:"postFunctions,omitempty"`
	HQID          string         `json:"hqId,omitempty"`
	// Evidence 與 Unverified 由總部重建產生；Unverified 未清除前不可發布。
	Evidence   string `json:"evidence,omitempty"`
	Unverified bool   `json:"unverified,omitempty"`
}

type Definition struct {
	Statuses    []int64      `json:"statuses"`
	Initial     int64        `json:"initial"`
	Transitions []Transition `json:"transitions"`
	// UnverifiedStatuses 是沒有取樣到可用轉換的狀態。
	UnverifiedStatuses []int64 `json:"unverifiedStatuses,omitempty"`
}

var (
	validatorTypes = []string{"field_required", "comment_required", "subtasks_done"}
	postTypes      = []string{"set_resolution", "clear_resolution", "assign_to_current", "assign_to_reporter", "unassign", "set_field"}
)

// Validate 檢查定義本身是否一致。
func (d Definition) Validate() error {
	if len(d.Statuses) == 0 || !slices.Contains(d.Statuses, d.Initial) {
		return errors.New("起始狀態必須是流程中的狀態")
	}
	seen := map[string]bool{}
	for _, t := range d.Transitions {
		if t.ID == "" || seen[t.ID] {
			return fmt.Errorf("轉換 ID 空白或重複：%q", t.ID)
		}
		seen[t.ID] = true
		if strings.TrimSpace(t.Name) == "" {
			return errors.New("轉換必須有名稱")
		}
		for _, s := range append(slices.Clone(t.From), t.To) {
			if !slices.Contains(d.Statuses, s) {
				return fmt.Errorf("轉換「%s」使用了不在流程中的狀態", t.Name)
			}
		}
		if t.Condition != nil {
			if err := t.Condition.validate(0); err != nil {
				return fmt.Errorf("轉換「%s」：%w", t.Name, err)
			}
		}
		for _, v := range t.Validators {
			if !slices.Contains(validatorTypes, v.Type) || (v.Type == "field_required" && v.Field == "") {
				return fmt.Errorf("轉換「%s」的驗證器設定不完整", t.Name)
			}
		}
		for _, p := range t.PostFunctions {
			if !slices.Contains(postTypes, p.Type) || (p.Type == "set_resolution" && p.ResolutionID == 0) || (p.Type == "set_field" && p.Field == "") {
				return fmt.Errorf("轉換「%s」的後置動作設定不完整", t.Name)
			}
		}
	}
	return nil
}

func (c Condition) validate(depth int) error {
	if depth > 5 {
		return errors.New("條件巢狀過深")
	}
	children := append(slices.Clone(c.All), c.Any...)
	if len(c.All) > 0 && len(c.Any) > 0 {
		return errors.New("同一層條件不可同時使用 all 與 any")
	}
	if len(children) > 0 {
		for _, child := range children {
			if err := child.validate(depth + 1); err != nil {
				return err
			}
		}
		return nil
	}
	switch {
	case c.Type == "role" && c.RoleID != 0, c.Type == "group" && c.GroupID != 0,
		c.Type == "permission" && c.Permission != "", c.Type == "assignee", c.Type == "reporter", c.Type == "subtasks_done":
		return nil
	}
	return errors.New("條件設定不完整")
}

// Facts 是評估條件所需的事實。
type Facts struct {
	RoleIDs      []int64
	GroupIDs     []int64
	Permissions  []string
	IsAssignee   bool
	IsReporter   bool
	SubtasksDone bool
}

// Met 回傳條件是否成立；nil 代表沒有限制。無法辨識的條件一律不成立。
func (c *Condition) Met(f Facts) bool {
	if c == nil {
		return true
	}
	if len(c.All) > 0 {
		for _, x := range c.All {
			if !x.Met(f) {
				return false
			}
		}
		return true
	}
	if len(c.Any) > 0 {
		for _, x := range c.Any {
			if x.Met(f) {
				return true
			}
		}
		return false
	}
	switch c.Type {
	case "role":
		return slices.Contains(f.RoleIDs, c.RoleID)
	case "group":
		return slices.Contains(f.GroupIDs, c.GroupID)
	case "assignee":
		return f.IsAssignee
	case "reporter":
		return f.IsReporter
	case "permission":
		return slices.Contains(f.Permissions, c.Permission)
	case "subtasks_done":
		return f.SubtasksDone
	}
	return false
}

// From 回傳從指定狀態可走的轉換（尚未檢查條件）。
func (d Definition) From(status int64) []Transition {
	var out []Transition
	for _, t := range d.Transitions {
		if (len(t.From) == 0 && t.To != status) || slices.Contains(t.From, status) {
			out = append(out, t)
		}
	}
	return out
}

// Unresolved 列出尚未人工確認的項目。
func (d Definition) Unresolved() []string {
	var out []string
	for _, t := range d.Transitions {
		if t.Unverified {
			out = append(out, "transition:"+t.ID)
		}
	}
	for _, s := range d.UnverifiedStatuses {
		out = append(out, fmt.Sprintf("status:%d", s))
	}
	return out
}

// For 回傳專案與類型適用的 workflow：類型專屬 → 專案預設 → 內建預設。
func For(ctx context.Context, db store.DBTX, projectID, typeID int64) (int64, Definition, error) {
	var id int64
	var d Definition
	err := db.QueryRow(ctx, `SELECT w.id, w.definition FROM workflow_schemes s JOIN workflows w ON w.id=s.workflow_id
		WHERE s.project_id=$1 AND (s.issue_type_id=$2 OR s.issue_type_id IS NULL) ORDER BY s.issue_type_id NULLS LAST LIMIT 1`, projectID, typeID).Scan(&id, &d)
	if errors.Is(err, pgx.ErrNoRows) {
		err = db.QueryRow(ctx, `SELECT id, definition FROM workflows ORDER BY id LIMIT 1`).Scan(&id, &d)
	}
	return id, d, err
}
