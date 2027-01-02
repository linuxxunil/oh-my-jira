package issue

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/linuxxunil/oh-my-jira/internal/notify"
	"github.com/linuxxunil/oh-my-jira/internal/perm"
	"github.com/linuxxunil/oh-my-jira/internal/store"
	"github.com/linuxxunil/oh-my-jira/internal/workflow"
)

var ErrTransitionUnavailable = errors.New("transition_unavailable")

// facts 收集評估條件需要的資料。
func facts(ctx context.Context, db store.DBTX, a Actor, i Issue) (workflow.Facts, error) {
	f := workflow.Facts{
		IsAssignee: i.AssigneeID != nil && *i.AssigneeID == a.User.ID,
		IsReporter: i.ReporterID != nil && *i.ReporterID == a.User.ID,
	}
	for _, p := range a.Perms.Of(i.ProjectID) {
		f.Permissions = append(f.Permissions, string(p))
	}
	err := db.QueryRow(ctx, `SELECT
		ARRAY(SELECT DISTINCT role_id FROM project_role_actors WHERE project_id=$1 AND (user_id=$2 OR group_id IN (SELECT group_id FROM group_members WHERE user_id=$2))),
		ARRAY(SELECT group_id FROM group_members WHERE user_id=$2),
		NOT EXISTS(SELECT 1 FROM issues c JOIN statuses s ON s.id=c.status_id WHERE c.parent_id=$3 AND NOT c.voided AND s.category <> 'done')`,
		i.ProjectID, a.User.ID, i.ID).Scan(&f.RoleIDs, &f.GroupIDs, &f.SubtasksDone)
	return f, err
}

func available(ctx context.Context, db store.DBTX, a Actor, i Issue) ([]workflow.Transition, error) {
	out := []workflow.Transition{}
	if !a.Perms.Can(i.ProjectID, perm.Transition) || i.RefOnly {
		return out, nil
	}
	_, def, err := workflow.For(ctx, db, i.ProjectID, i.TypeID)
	if err != nil {
		return nil, err
	}
	f, err := facts(ctx, db, a, i)
	if err != nil {
		return nil, err
	}
	for _, t := range def.From(i.StatusID) {
		if t.Condition.Met(f) {
			out = append(out, t)
		}
	}
	return out, nil
}

// Transitions 回傳使用者目前可執行的轉換。
func (s *Service) Transitions(ctx context.Context, a Actor, i Issue) ([]workflow.Transition, error) {
	return available(ctx, s.Pool, a, i)
}

type TransitionInput struct {
	TransitionID string                     `json:"transitionId"`
	Fields       map[string]json.RawMessage `json:"fields"`
}

// Transition 在單一交易中執行轉換：任何一步失敗，狀態與欄位都不變。
func (s *Service) Transition(ctx context.Context, a Actor, id int64, in TransitionInput) (Issue, error) {
	var out Issue
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		i, err := editable(ctx, tx, a, id, perm.Transition)
		if err != nil {
			return err
		}
		options, err := available(ctx, tx, a, i)
		if err != nil {
			return err
		}
		n := slices.IndexFunc(options, func(t workflow.Transition) bool { return t.ID == in.TransitionID })
		if n < 0 {
			return ErrTransitionUnavailable
		}
		t := options[n]

		// 畫面欄位
		onScreen := map[string]bool{}
		required := map[string]bool{}
		for _, f := range t.Screen {
			onScreen[f.Field] = true
			if f.Required {
				required[f.Field] = true
			}
		}
		fields := map[string]json.RawMessage{}
		comment := ""
		var resolution *int64
		resolutionGiven := false
		for name, raw := range in.Fields {
			if !onScreen[name] {
				return &FieldError{"unknown_field", name}
			}
			switch name {
			case "comment":
				if err := json.Unmarshal(raw, &comment); err != nil {
					return &FieldError{"invalid_value", name}
				}
			case "resolutionId":
				if err := json.Unmarshal(raw, &resolution); err != nil {
					return &FieldError{"invalid_value", name}
				}
				resolutionGiven = resolution != nil
			default:
				fields[name] = raw
			}
		}
		comment = strings.TrimSpace(comment)
		items, err := s.apply(ctx, tx, a, i, fields, required)
		if err != nil {
			return err
		}
		after, err := byID(ctx, tx, id)
		if err != nil {
			return err
		}
		for name := range required {
			missing := value(after, name) == nil || value(after, name) == ""
			if name == "comment" {
				missing = comment == ""
			}
			if name == "resolutionId" {
				missing = !resolutionGiven && !slices.ContainsFunc(t.PostFunctions, func(p workflow.PostFunction) bool { return p.Type == "set_resolution" })
			}
			if missing {
				return &FieldError{"required", name}
			}
		}

		// 驗證器
		f, err := facts(ctx, tx, a, after)
		if err != nil {
			return err
		}
		for _, v := range t.Validators {
			switch v.Type {
			case "comment_required":
				if comment == "" {
					return &FieldError{"required", "comment"}
				}
			case "field_required":
				if x := value(after, v.Field); x == nil || x == "" {
					return &FieldError{"required", v.Field}
				}
			case "subtasks_done":
				if !f.SubtasksDone {
					return &FieldError{"subtasks_open", "status"}
				}
			}
		}

		// 後置動作
		newResolution := i.ResolutionID
		if resolutionGiven {
			newResolution = resolution
		}
		for _, p := range t.PostFunctions {
			set := map[string]json.RawMessage{}
			switch p.Type {
			case "set_resolution":
				if !resolutionGiven {
					newResolution = &p.ResolutionID
				}
			case "clear_resolution":
				newResolution = nil
			case "assign_to_current":
				set["assigneeId"], _ = json.Marshal(a.User.ID)
			case "assign_to_reporter":
				set["assigneeId"], _ = json.Marshal(i.ReporterID)
			case "unassign":
				set["assigneeId"] = json.RawMessage("null")
			case "set_field":
				set[p.Field] = p.Value
			}
			if len(set) > 0 {
				current, err := byID(ctx, tx, id)
				if err != nil {
					return err
				}
				// 後置動作是流程設定的結果，不受執行者的指派權限限制
				system := a
				system.Perms = perm.Set{Admin: true}
				more, err := s.apply(ctx, tx, system, current, set, nil)
				if err != nil {
					return err
				}
				items = append(items, more...)
			}
		}

		var fromName, toName string
		if err := tx.QueryRow(ctx, `SELECT (SELECT name FROM statuses WHERE id=$1), (SELECT name FROM statuses WHERE id=$2)`, i.StatusID, t.To).Scan(&fromName, &toName); err != nil {
			return err
		}
		items = append(items, Item{Field: "status", From: i.StatusID, To: t.To, FromText: fromName, ToText: toName})
		if !same(ptrValue(i.ResolutionID), ptrValue(newResolution)) {
			text := func(p *int64) string {
				var name string
				if p != nil {
					_ = tx.QueryRow(ctx, `SELECT name FROM resolutions WHERE id=$1`, *p).Scan(&name)
				}
				return name
			}
			items = append(items, Item{Field: "resolution", From: ptrValue(i.ResolutionID), To: ptrValue(newResolution), FromText: text(i.ResolutionID), ToText: text(newResolution)})
		}
		if _, err := tx.Exec(ctx, `UPDATE issues SET status_id=$2, resolution_id=$3, updated_at=now(),
			resolved_at = CASE WHEN $3::bigint IS NULL THEN NULL WHEN resolution_id IS NULL THEN now() ELSE resolved_at END WHERE id=$1`, id, t.To, newResolution); err != nil {
			return err
		}
		events := []notify.Event{{Kind: "transitioned"}}
		if comment != "" {
			var commentID int64
			if err := tx.QueryRow(ctx, `INSERT INTO comments (issue_id, author_id, body) VALUES ($1,$2,$3) RETURNING id`, id, a.User.ID, comment).Scan(&commentID); err != nil {
				return err
			}
			mentioned, err := notify.Mentions(ctx, tx, comment)
			if err != nil {
				return err
			}
			items = append(items, Item{Field: "comment", To: commentID, ToText: comment})
			events = append(events, notify.Event{Kind: "mentioned", Users: mentioned})
		}
		if err := record(ctx, tx, id, a, items); err != nil {
			return err
		}
		if out, err = byID(ctx, tx, id); err != nil {
			return err
		}
		if !same(ptrValue(i.AssigneeID), ptrValue(out.AssigneeID)) && out.AssigneeID != nil {
			events = append(events, notify.Event{Kind: "assigned"})
		}
		return notify.Emit(ctx, tx, a.User.ID, a.Source, id, events...)
	})
	return out, err
}

func ptrValue(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}
