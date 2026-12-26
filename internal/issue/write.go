package issue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/linuxxunil/oh-my-jira/internal/notify"
	"github.com/linuxxunil/oh-my-jira/internal/perm"
)

func isNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

var columns = map[string]string{
	"summary": "summary", "description": "description", "environment": "environment", "priorityId": "priority_id",
	"assigneeId": "assignee_id", "reporterId": "reporter_id", "duedate": "duedate", "labels": "labels",
	"originalEstimate": "original_estimate", "remainingEstimate": "remaining_estimate",
	"epicId": "epic_id", "parentLinkId": "parent_link_id", "parentId": "parent_id",
}

// store 寫入一個已驗證的欄位值。
func storeField(ctx context.Context, tx pgx.Tx, id int64, field string, v any) error {
	var err error
	switch field {
	case "componentIds":
		if _, err = tx.Exec(ctx, `DELETE FROM issue_components WHERE issue_id=$1`, id); err == nil && v != nil {
			_, err = tx.Exec(ctx, `INSERT INTO issue_components SELECT $1, unnest($2::bigint[])`, id, v)
		}
	case "fixVersionIds", "affectedVersionIds":
		kind := "fix"
		if field == "affectedVersionIds" {
			kind = "affects"
		}
		if _, err = tx.Exec(ctx, `DELETE FROM issue_versions WHERE issue_id=$1 AND kind=$2`, id, kind); err == nil && v != nil {
			_, err = tx.Exec(ctx, `INSERT INTO issue_versions SELECT $1, unnest($2::bigint[]), $3`, id, v, kind)
		}
	case "labels":
		if v == nil {
			v = []string{}
		}
		_, err = tx.Exec(ctx, `UPDATE issues SET labels=$2 WHERE id=$1`, id, v)
	case "duedate":
		_, err = tx.Exec(ctx, `UPDATE issues SET duedate=$2::text::date WHERE id=$1`, id, v)
	default:
		if column, ok := columns[field]; ok {
			_, err = tx.Exec(ctx, `UPDATE issues SET `+column+`=$2 WHERE id=$1`, id, v)
			break
		}
		key := strings.TrimPrefix(field, "cf_")
		if v == nil {
			_, err = tx.Exec(ctx, `UPDATE issues SET custom = custom - $2::text WHERE id=$1`, id, key)
			break
		}
		raw, e := json.Marshal(v)
		if e != nil {
			return e
		}
		_, err = tx.Exec(ctx, `UPDATE issues SET custom = jsonb_set(custom, ARRAY[$2::text], $3::jsonb) WHERE id=$1`, id, key, string(raw))
	}
	return err
}

// apply 驗證並寫入多個欄位，回傳歷史項目。required 中的欄位不可清空。
func (s *Service) apply(ctx context.Context, tx pgx.Tx, a Actor, i Issue, fields map[string]json.RawMessage, required map[string]bool) ([]Item, error) {
	names := make([]string, 0, len(fields))
	for f := range fields {
		names = append(names, f)
	}
	slices.Sort(names)
	var items []Item
	for _, field := range names {
		v, err := s.parse(ctx, tx, i, field, fields[field], a)
		if err != nil {
			return nil, err
		}
		if field == "assigneeId" && !a.Perms.Can(i.ProjectID, perm.Assign) {
			return nil, ErrForbidden
		}
		if required[field] && (v == nil || v == "") {
			return nil, &FieldError{"required", field}
		}
		old := value(i, field)
		if same(old, v) {
			continue
		}
		items = append(items, Item{Field: s.fieldName(ctx, tx, field), From: old, To: v,
			FromText: s.display(ctx, tx, field, old), ToText: s.display(ctx, tx, field, v)})
		if err := storeField(ctx, tx, i.ID, field, v); err != nil {
			return nil, err
		}
	}
	return items, nil
}

type CreateInput struct {
	ProjectKey string                     `json:"projectKey"`
	TypeID     int64                      `json:"typeId"`
	Fields     map[string]json.RawMessage `json:"fields"`
}

// Create 建立本地 issue 並給暫時編號 <KEY>-L<序號>。
func (s *Service) Create(ctx context.Context, a Actor, in CreateInput) (Issue, error) {
	var created Issue
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var projectID int64
		var key string
		if err := tx.QueryRow(ctx, `SELECT id, key FROM projects WHERE key=$1`, strings.ToUpper(in.ProjectKey)).Scan(&projectID, &key); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		if !a.Perms.Can(projectID, perm.Browse) {
			return ErrNotFound
		}
		if !a.Perms.Can(projectID, perm.Create) {
			return ErrForbidden
		}
		var kind string
		if err := tx.QueryRow(ctx, `SELECT kind FROM issue_types WHERE id=$1 AND project_id=$2`, in.TypeID, projectID).Scan(&kind); err != nil {
			if isNoRows(err) {
				return &FieldError{"invalid_value", "typeId"}
			}
			return err
		}
		screen, err := Screen(ctx, tx, projectID, in.TypeID, "create")
		if err != nil {
			return err
		}
		required := map[string]bool{"summary": true}
		if kind == "subtask" {
			required["parentId"] = true
		}
		for _, f := range screen {
			if f.Required {
				required[f.Field] = true
			}
		}
		for f := range required {
			if raw, ok := in.Fields[f]; !ok || isNull(raw) {
				return &FieldError{"required", f}
			}
		}
		status, err := initialStatus(ctx, tx, projectID, in.TypeID)
		if err != nil {
			return err
		}
		var seq int
		if err := tx.QueryRow(ctx, `UPDATE projects SET local_seq = local_seq + 1 WHERE id=$1 RETURNING local_seq`, projectID).Scan(&seq); err != nil {
			return err
		}
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO issues (project_id, type_id, key, summary, status_id, priority_id, reporter_id, creator_id)
			VALUES ($1,$2,$3,'',$4,(SELECT id FROM priorities WHERE name='Medium'),$5,$5) RETURNING id`,
			projectID, in.TypeID, fmt.Sprintf("%s-L%d", key, seq), status, a.User.ID).Scan(&id); err != nil {
			return err
		}
		i, err := byID(ctx, tx, id)
		if err != nil {
			return err
		}
		fields := in.Fields
		if _, err := s.apply(ctx, tx, a, i, fields, required); err != nil {
			return err
		}
		if raw, ok := fields["originalEstimate"]; ok && !isNull(raw) {
			if _, err := tx.Exec(ctx, `UPDATE issues SET remaining_estimate = coalesce(remaining_estimate, original_estimate) WHERE id=$1`, id); err != nil {
				return err
			}
		}
		if err := record(ctx, tx, id, a, []Item{{Field: "created", ToText: fmt.Sprintf("%s-L%d", key, seq)}}); err != nil {
			return err
		}
		if created, err = byID(ctx, tx, id); err != nil {
			return err
		}
		events := []notify.Event{{Kind: "created"}}
		if created.AssigneeID != nil {
			events = append(events, notify.Event{Kind: "assigned"})
		}
		if ids, err := notify.Mentions(ctx, tx, created.Description); err != nil {
			return err
		} else if len(ids) > 0 {
			events = append(events, notify.Event{Kind: "mentioned", Users: ids})
		}
		return notify.Emit(ctx, tx, a.User.ID, a.Source, id, events...)
	})
	return created, err
}

type UpdateInput struct {
	Changes map[string]json.RawMessage `json:"changes"`
	// Original 是使用者開啟編輯時看到的值；不一致代表他人已修改。
	Original map[string]json.RawMessage `json:"original"`
}

// Update 修改欄位。只有同一欄位被他人先改時才算衝突。
func (s *Service) Update(ctx context.Context, a Actor, id int64, in UpdateInput) (Issue, error) {
	var out Issue
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		need := perm.Edit
		if len(in.Changes) == 1 {
			if _, ok := in.Changes["assigneeId"]; ok {
				need = perm.Assign
			}
		}
		i, err := editable(ctx, tx, a, id, need)
		if err != nil {
			return err
		}
		conflicts := map[string]any{}
		for field, raw := range in.Original {
			if _, changing := in.Changes[field]; !changing {
				continue
			}
			var seen any
			if err := json.Unmarshal(raw, &seen); err != nil {
				return &FieldError{"invalid_value", field}
			}
			current := value(i, field)
			if isNull(raw) && (current == nil || current == "") {
				continue
			}
			if !same(current, seen) && !sameAsNew(current, in.Changes[field]) {
				conflicts[field] = current
			}
		}
		if len(conflicts) > 0 {
			return &ConflictError{conflicts}
		}
		screen, err := Screen(ctx, tx, i.ProjectID, i.TypeID, "edit")
		if err != nil {
			return err
		}
		required := map[string]bool{"summary": true}
		for _, f := range screen {
			if f.Required {
				required[f.Field] = true
			}
		}
		items, err := s.apply(ctx, tx, a, i, in.Changes, required)
		if err != nil {
			return err
		}
		if len(items) > 0 {
			if err := touch(ctx, tx, id); err != nil {
				return err
			}
			if err := record(ctx, tx, id, a, items); err != nil {
				return err
			}
		}
		if out, err = byID(ctx, tx, id); err != nil {
			return err
		}
		if len(items) == 0 {
			return nil
		}
		events := []notify.Event{{Kind: "updated"}}
		if !same(value(i, "assigneeId"), value(out, "assigneeId")) && out.AssigneeID != nil {
			events = append(events, notify.Event{Kind: "assigned"})
		}
		if i.Description != out.Description {
			fresh, err := newMentions(ctx, tx, i.Description, out.Description)
			if err != nil {
				return err
			}
			if len(fresh) > 0 {
				events = append(events, notify.Event{Kind: "mentioned", Users: fresh})
			}
		}
		return notify.Emit(ctx, tx, a.User.ID, a.Source, id, events...)
	})
	return out, err
}

func sameAsNew(current any, raw json.RawMessage) bool {
	var v any
	return json.Unmarshal(raw, &v) == nil && same(current, v)
}

func newMentions(ctx context.Context, tx pgx.Tx, before, after string) ([]int64, error) {
	old, err := notify.Mentions(ctx, tx, before)
	if err != nil {
		return nil, err
	}
	now, err := notify.Mentions(ctx, tx, after)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(now, func(id int64) bool { return slices.Contains(old, id) }), nil
}

// Rekey 把 issue 換成總部 key，舊編號保留為別名。
func (s *Service) Rekey(ctx context.Context, tx pgx.Tx, id int64, newKey string) error {
	var old string
	if err := tx.QueryRow(ctx, `SELECT key FROM issues WHERE id=$1 FOR UPDATE`, id).Scan(&old); err != nil {
		return err
	}
	if old == newKey {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE issues SET key=$2, hq_key=$2, updated_at=now() WHERE id=$1`, id, newKey); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO issue_aliases (alias, issue_id) VALUES ($1,$2) ON CONFLICT (alias) DO NOTHING`, old, id)
	return err
}

// Void 把尚未回寫的本地 issue 標記為「作廢、不回寫」。
func (s *Service) Void(ctx context.Context, a Actor, id int64, voided bool) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		i, err := editable(ctx, tx, a, id, perm.Browse)
		if err != nil {
			return err
		}
		var lead *int64
		var inHQ bool
		if err := tx.QueryRow(ctx, `SELECT p.lead_id, i.hq_id IS NOT NULL OR i.hq_key IS NOT NULL FROM issues i JOIN projects p ON p.id=i.project_id WHERE i.id=$1`, id).Scan(&lead, &inHQ); err != nil {
			return err
		}
		creator := i.CreatorID != nil && *i.CreatorID == a.User.ID
		if !creator && !(lead != nil && *lead == a.User.ID) && !a.Perms.Can(i.ProjectID, perm.Administer) {
			return ErrForbidden
		}
		if inHQ {
			return ErrAlreadyInHQ
		}
		if i.Voided == voided {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE issues SET voided=$2, updated_at=now() WHERE id=$1`, id, voided); err != nil {
			return err
		}
		return record(ctx, tx, id, a, []Item{{Field: "voided", From: i.Voided, To: voided, FromText: fmt.Sprint(i.Voided), ToText: fmt.Sprint(voided)}})
	})
}
