package issue

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/linuxxunil/oh-my-jira/internal/store"
)

type CustomField struct {
	ID      int64    `json:"id"`
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Options []Option `json:"options"`
}

// Option 是選單值；串接選單有 Children。
type Option struct {
	Value    string   `json:"value"`
	Children []string `json:"children,omitempty"`
}

type cascadeValue struct {
	Parent string `json:"parent"`
	Child  string `json:"child,omitempty"`
}

// ScreenField 是畫面上的一個欄位。
type ScreenField struct {
	Field    string `json:"field"`
	Required bool   `json:"required"`
}

// SystemFields 是可放到畫面上的系統欄位。
var SystemFields = []string{"summary", "description", "environment", "priorityId", "assigneeId", "reporterId", "labels",
	"componentIds", "fixVersionIds", "affectedVersionIds", "duedate", "originalEstimate", "remainingEstimate",
	"epicId", "parentLinkId", "parentId"}

// Screen 回傳畫面欄位：類型專屬設定 → 專案預設 → 內建預設。
func Screen(ctx context.Context, db store.DBTX, projectID, typeID int64, kind string) ([]ScreenField, error) {
	var raw []byte
	err := db.QueryRow(ctx, `SELECT fields FROM screens WHERE project_id=$1 AND kind=$2 AND (issue_type_id=$3 OR issue_type_id IS NULL)
		ORDER BY issue_type_id NULLS LAST LIMIT 1`, projectID, kind, typeID).Scan(&raw)
	if err == nil {
		var out []ScreenField
		return out, json.Unmarshal(raw, &out)
	}
	if !isNoRows(err) {
		return nil, err
	}
	names := []string{"priorityId", "description", "assigneeId", "labels", "componentIds", "fixVersionIds", "affectedVersionIds", "duedate", "originalEstimate", "epicId"}
	if kind != "create" {
		names = append(names, "environment", "reporterId", "remainingEstimate", "parentLinkId")
	}
	out := []ScreenField{{"summary", true}}
	for _, n := range names {
		out = append(out, ScreenField{Field: n})
	}
	return out, nil
}

// value 回傳欄位目前值的標準形式（空值一律 nil，清單排序）。
func value(i Issue, field string) any {
	ptr := func(p *int64) any {
		if p == nil {
			return nil
		}
		return *p
	}
	num := func(p *int) any {
		if p == nil {
			return nil
		}
		return *p
	}
	list := func(v []int64) any {
		if len(v) == 0 {
			return nil
		}
		return v
	}
	switch field {
	case "summary":
		return i.Summary
	case "description":
		return i.Description
	case "environment":
		return i.Environment
	case "priorityId":
		return ptr(i.PriorityID)
	case "assigneeId":
		return ptr(i.AssigneeID)
	case "reporterId":
		return ptr(i.ReporterID)
	case "epicId":
		return ptr(i.EpicID)
	case "parentLinkId":
		return ptr(i.ParentLinkID)
	case "parentId":
		return ptr(i.ParentID)
	case "labels":
		if len(i.Labels) == 0 {
			return nil
		}
		v := slices.Clone(i.Labels)
		slices.Sort(v)
		return v
	case "componentIds":
		return list(i.ComponentIDs)
	case "fixVersionIds":
		return list(i.FixVersionIDs)
	case "affectedVersionIds":
		return list(i.AffectedVersionIDs)
	case "duedate":
		if i.Duedate == nil {
			return nil
		}
		return *i.Duedate
	case "originalEstimate":
		return num(i.OriginalEstimate)
	case "remainingEstimate":
		return num(i.RemainingEstimate)
	}
	if id, ok := strings.CutPrefix(field, "cf_"); ok {
		return i.Custom[id]
	}
	return nil
}

func same(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	var na, nb any
	_ = json.Unmarshal(x, &na)
	_ = json.Unmarshal(y, &nb)
	x, _ = json.Marshal(na)
	y, _ = json.Marshal(nb)
	return bytes.Equal(x, y)
}

func decode[T any](raw json.RawMessage, field string) (T, error) {
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		return v, &FieldError{"invalid_value", field}
	}
	return v, nil
}

func cleanList(in []string) []string {
	out := []string{}
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	slices.Sort(out)
	return out
}

func isNull(raw json.RawMessage) bool {
	s := string(bytes.TrimSpace(raw))
	return s == "" || s == "null" || s == `""` || s == "[]"
}

// parse 驗證並轉成標準形式。空值回傳 nil。
func (s *Service) parse(ctx context.Context, db store.DBTX, i Issue, field string, raw json.RawMessage, a Actor) (any, error) {
	bad := &FieldError{"invalid_value", field}
	switch field {
	case "summary":
		v, err := decode[string](raw, field)
		v = strings.TrimSpace(v)
		if err != nil || v == "" {
			return nil, &FieldError{"required", field}
		}
		if len([]rune(v)) > 255 || strings.ContainsAny(v, "\r\n") {
			return nil, bad
		}
		return v, nil
	case "description", "environment":
		if string(raw) == "null" {
			return "", nil
		}
		v, err := decode[string](raw, field)
		return v, err // 原文逐字保存
	}
	if isNull(raw) {
		return nil, nil
	}
	exists := func(query string, args ...any) error {
		var found bool
		if err := db.QueryRow(ctx, query, args...).Scan(&found); err != nil {
			return err
		}
		if !found {
			return bad
		}
		return nil
	}
	switch field {
	case "priorityId":
		v, err := decode[int64](raw, field)
		if err != nil {
			return nil, err
		}
		return v, exists(`SELECT EXISTS(SELECT 1 FROM priorities WHERE id=$1)`, v)
	case "assigneeId", "reporterId":
		v, err := decode[int64](raw, field)
		if err != nil {
			return nil, err
		}
		return v, exists(`SELECT EXISTS(SELECT 1 FROM users WHERE id=$1 AND (active OR kind='placeholder'))`, v)
	case "labels":
		v, err := decode[[]string](raw, field)
		if err != nil {
			return nil, err
		}
		v = cleanList(v)
		for _, l := range v {
			if strings.ContainsAny(l, " \t\r\n") || len(l) > 255 {
				return nil, &FieldError{"label_no_space", field}
			}
		}
		if len(v) == 0 {
			return nil, nil
		}
		return v, nil
	case "componentIds", "fixVersionIds", "affectedVersionIds":
		v, err := decode[[]int64](raw, field)
		if err != nil {
			return nil, err
		}
		slices.Sort(v)
		v = slices.Compact(v)
		table := "versions"
		if field == "componentIds" {
			table = "components"
		}
		return v, exists(`SELECT count(*) = cardinality($2::bigint[]) FROM `+table+` WHERE project_id=$1 AND id = ANY($2)`, i.ProjectID, v)
	case "duedate":
		v, err := decode[string](raw, field)
		if _, e := time.Parse(time.DateOnly, v); err != nil || e != nil {
			return nil, bad
		}
		return v, nil
	case "originalEstimate", "remainingEstimate":
		v, err := decode[int](raw, field)
		if err != nil || v < 0 {
			return nil, bad
		}
		return v, nil
	case "epicId", "parentLinkId", "parentId":
		v, err := decode[int64](raw, field)
		if err != nil {
			return nil, err
		}
		return v, s.checkParent(ctx, db, a, i, field, v)
	}
	return s.parseCustom(ctx, db, i, field, raw)
}

func (s *Service) customField(ctx context.Context, db store.DBTX, field string) (CustomField, error) {
	var f CustomField
	id, ok := strings.CutPrefix(field, "cf_")
	n, err := strconv.ParseInt(id, 10, 64)
	if !ok || err != nil {
		return f, &FieldError{"unknown_field", field}
	}
	err = db.QueryRow(ctx, `SELECT id, name, type, options FROM custom_fields WHERE id=$1`, n).Scan(&f.ID, &f.Name, &f.Type, &f.Options)
	if isNoRows(err) {
		return f, &FieldError{"unknown_field", field}
	}
	return f, err
}

func (s *Service) parseCustom(ctx context.Context, db store.DBTX, i Issue, field string, raw json.RawMessage) (any, error) {
	f, err := s.customField(ctx, db, field)
	if err != nil {
		return nil, err
	}
	bad := &FieldError{"invalid_value", field}
	option := func(v string) bool {
		return slices.ContainsFunc(f.Options, func(o Option) bool { return o.Value == v })
	}
	switch f.Type {
	case "unsupported":
		return nil, &FieldError{"field_read_only", field}
	case "text", "textarea":
		return decode[string](raw, field)
	case "number":
		return decode[float64](raw, field)
	case "date":
		v, err := decode[string](raw, field)
		if _, e := time.Parse(time.DateOnly, v); err != nil || e != nil {
			return nil, bad
		}
		return v, nil
	case "select":
		v, err := decode[string](raw, field)
		if err != nil || !option(v) {
			return nil, bad
		}
		return v, nil
	case "multiselect":
		v, err := decode[[]string](raw, field)
		if err != nil {
			return nil, err
		}
		v = cleanList(v)
		for _, x := range v {
			if !option(x) {
				return nil, bad
			}
		}
		return v, nil
	case "cascade":
		v, err := decode[cascadeValue](raw, field)
		if err != nil {
			return nil, err
		}
		at := slices.IndexFunc(f.Options, func(o Option) bool { return o.Value == v.Parent })
		if at < 0 || (v.Child != "" && !slices.Contains(f.Options[at].Children, v.Child)) {
			return nil, bad
		}
		return v, nil
	case "labels":
		v, err := decode[[]string](raw, field)
		return cleanList(v), err
	case "user", "version":
		v, err := decode[int64](raw, field)
		if err != nil {
			return nil, err
		}
		query, args := `SELECT EXISTS(SELECT 1 FROM users WHERE id=$1)`, []any{v}
		if f.Type == "version" {
			query, args = `SELECT EXISTS(SELECT 1 FROM versions WHERE id=$1 AND project_id=$2)`, []any{v, i.ProjectID}
		}
		var found bool
		if err := db.QueryRow(ctx, query, args...).Scan(&found); err != nil || !found {
			return nil, bad
		}
		return v, nil
	}
	return nil, bad
}

// display 把值轉成歷史紀錄中可讀的文字。
func (s *Service) display(ctx context.Context, db store.DBTX, field string, v any) string {
	if v == nil {
		return ""
	}
	names := func(query string, arg any) string {
		var out string
		_ = db.QueryRow(ctx, query, arg).Scan(&out)
		return out
	}
	switch field {
	case "priorityId":
		return names(`SELECT name FROM priorities WHERE id=$1`, v)
	case "assigneeId", "reporterId":
		return names(`SELECT display_name FROM users WHERE id=$1`, v)
	case "epicId", "parentLinkId", "parentId":
		return names(`SELECT key FROM issues WHERE id=$1`, v)
	case "componentIds":
		return names(`SELECT string_agg(name, ', ' ORDER BY name) FROM components WHERE id = ANY($1)`, v)
	case "fixVersionIds", "affectedVersionIds":
		return names(`SELECT string_agg(name, ', ' ORDER BY name) FROM versions WHERE id = ANY($1)`, v)
	}
	if strings.HasPrefix(field, "cf_") {
		if f, err := s.customField(ctx, db, field); err == nil {
			switch f.Type {
			case "user":
				return names(`SELECT display_name FROM users WHERE id=$1`, v)
			case "version":
				return names(`SELECT name FROM versions WHERE id=$1`, v)
			case "cascade":
				raw, _ := json.Marshal(v)
				var c cascadeValue
				_ = json.Unmarshal(raw, &c)
				return strings.TrimSuffix(c.Parent+" - "+c.Child, " - ")
			}
		}
	}
	if list, ok := v.([]string); ok {
		return strings.Join(list, " ")
	}
	return fmt.Sprint(v)
}

// fieldName 是歷史紀錄中的欄位名稱；自訂欄位用其名稱。
func (s *Service) fieldName(ctx context.Context, db store.DBTX, field string) string {
	if strings.HasPrefix(field, "cf_") {
		if f, err := s.customField(ctx, db, field); err == nil {
			return f.Name
		}
	}
	return field
}
