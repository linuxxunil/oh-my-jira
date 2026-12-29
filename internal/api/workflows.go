package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/linuxxunil/oh-my-jira/internal/issue"
	"github.com/linuxxunil/oh-my-jira/internal/perm"
	"github.com/linuxxunil/oh-my-jira/internal/workflow"
)

func (s *server) getTransitions(w http.ResponseWriter, r *http.Request, i issue.Issue) error {
	t, err := s.Issues.Transitions(r.Context(), actor(r), i)
	if err != nil {
		return err
	}
	return ok(w, t)
}

func (s *server) doTransition(w http.ResponseWriter, r *http.Request, i issue.Issue) error {
	var in issue.TransitionInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	out, err := s.Issues.Transition(r.Context(), actor(r), i.ID, in)
	if err != nil {
		return err
	}
	return ok(w, out)
}

func (s *server) addStatus(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Name, Category string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || !slices.Contains([]string{"todo", "doing", "done"}, in.Category) {
		return badRequest("invalid_value", "field", "status")
	}
	var id int64
	if err := s.Pool.QueryRow(r.Context(), `INSERT INTO statuses (name, category) VALUES ($1,$2) RETURNING id`, in.Name, in.Category).Scan(&id); err != nil {
		return err
	}
	return ok(w, map[string]int64{"id": id})
}

type workflowDTO struct {
	ID         int64                `json:"id"`
	Name       string               `json:"name"`
	Definition workflow.Definition  `json:"definition"`
	Draft      *workflow.Definition `json:"draft"`
}

func (s *server) listWorkflows(w http.ResponseWriter, r *http.Request) error {
	items, err := list[workflowDTO](s, r, `SELECT id, name, definition, draft FROM workflows ORDER BY id`)
	if err != nil {
		return err
	}
	return ok(w, items)
}

func (s *server) createWorkflow(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name     string
		CopyFrom int64
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return badRequest("required", "field", "name")
	}
	var id int64
	if err := s.Pool.QueryRow(r.Context(), `INSERT INTO workflows (name, definition)
		SELECT $1, definition FROM workflows WHERE id = CASE WHEN $2 = 0 THEN (SELECT min(id) FROM workflows) ELSE $2 END RETURNING id`, in.Name, in.CopyFrom).Scan(&id); err != nil {
		return err
	}
	return ok(w, map[string]int64{"id": id})
}

// checkDefinition 驗證定義並確認參照的狀態與 resolution 存在。
func (s *server) checkDefinition(r *http.Request, d workflow.Definition) error {
	if err := d.Validate(); err != nil {
		return errCode(http.StatusBadRequest, "invalid_workflow", "detail", err.Error())
	}
	var found int
	if err := s.Pool.QueryRow(r.Context(), `SELECT count(*) FROM statuses WHERE id = ANY($1)`, d.Statuses).Scan(&found); err != nil {
		return err
	}
	if found != len(d.Statuses) {
		return badRequest("invalid_value", "field", "status")
	}
	return nil
}

func (s *server) saveDraft(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var d workflow.Definition
	if err := readJSON(r, &d); err != nil {
		return err
	}
	if err := s.checkDefinition(r, d); err != nil {
		return err
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	tag, err := s.Pool.Exec(r.Context(), `UPDATE workflows SET draft=$2, updated_at=now() WHERE id=$1`, id, raw)
	if err == nil && tag.RowsAffected() == 0 {
		return errNotFound
	}
	return done(w, err)
}

func (s *server) discardDraft(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	_, err = s.Pool.Exec(r.Context(), `UPDATE workflows SET draft=NULL WHERE id=$1`, id)
	return done(w, err)
}

// effectiveWorkflow 是 issue i 適用的 workflow ID。
const effectiveWorkflow = `coalesce(
	(SELECT workflow_id FROM workflow_schemes WHERE project_id=i.project_id AND issue_type_id=i.type_id),
	(SELECT workflow_id FROM workflow_schemes WHERE project_id=i.project_id AND issue_type_id IS NULL),
	(SELECT min(id) FROM workflows))`

type stranded struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// migrate 把因這次變更而落在流程之外的 issue 移到指定狀態；缺少對應時整筆回滾並列出需要指定的狀態。
// affected 限定這次變更影響的 issue：其他本來就在流程外的（例如剛匯入的）不可被牽動。唯讀參照永遠不改。
func migrate(r *http.Request, tx pgx.Tx, mapping map[string]int64, affected string, args ...any) error {
	ctx := r.Context()
	rows, err := tx.Query(ctx, `SELECT i.id, i.status_id, w.definition FROM issues i JOIN workflows w ON w.id=`+effectiveWorkflow+`
		WHERE NOT (w.definition->'statuses' @> to_jsonb(i.status_id)) AND NOT i.ref_only AND `+affected+` FOR UPDATE OF i`, args...)
	if err != nil {
		return err
	}
	type row struct {
		ID, Status int64
		Def        workflow.Definition
	}
	issues, err := pgx.CollectRows(rows, pgx.RowToStructByPos[row])
	if err != nil {
		return err
	}
	missing := map[int64]int{}
	targets := []int64{}
	for _, i := range issues {
		to, found := mapping[strconv.FormatInt(i.Status, 10)]
		if !found || !slices.Contains(i.Def.Statuses, to) {
			missing[i.Status]++
			for _, t := range i.Def.Statuses {
				if !slices.Contains(targets, t) {
					targets = append(targets, t)
				}
			}
		}
	}
	if len(missing) > 0 {
		need := []stranded{}
		for id, n := range missing {
			var name string
			if err := tx.QueryRow(ctx, `SELECT name FROM statuses WHERE id=$1`, id).Scan(&name); err != nil {
				return err
			}
			need = append(need, stranded{id, name, n})
		}
		slices.SortFunc(need, func(a, b stranded) int { return int(a.ID - b.ID) })
		e := errCode(http.StatusConflict, "migration_required")
		e.Data = map[string]any{"statuses": need, "targets": targets}
		return e
	}
	for _, i := range issues {
		to := mapping[strconv.FormatInt(i.Status, 10)]
		if _, err := tx.Exec(ctx, `UPDATE issues SET status_id=$2, updated_at=now() WHERE id=$1`, i.ID, to); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO changes (issue_id, actor_id, source, items)
			SELECT $1,$2,'user', jsonb_build_array(jsonb_build_object('field','status','from',$3::bigint,'to',$4::bigint,
				'fromText',(SELECT name FROM statuses WHERE id=$3),'toText',(SELECT name FROM statuses WHERE id=$4)))`,
			i.ID, currentUser(r).ID, i.Status, to); err != nil {
			return err
		}
	}
	return nil
}

func (s *server) publishWorkflow(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct{ Mapping map[string]int64 }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	return done(w, pgx.BeginFunc(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var draft *workflow.Definition
		if err := tx.QueryRow(r.Context(), `SELECT draft FROM workflows WHERE id=$1 FOR UPDATE`, id).Scan(&draft); err != nil {
			return err
		}
		if draft == nil {
			return errCode(http.StatusConflict, "no_draft")
		}
		if open := draft.Unresolved(); len(open) > 0 {
			e := errCode(http.StatusConflict, "workflow_unverified")
			e.Data = open
			return e
		}
		var before []int64
		if err := tx.QueryRow(r.Context(), `SELECT ARRAY(SELECT jsonb_array_elements_text(definition->'statuses')::bigint) FROM workflows WHERE id=$1`, id).Scan(&before); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE workflows SET definition=draft, draft=NULL, updated_at=now() WHERE id=$1`, id); err != nil {
			return err
		}
		// 只處理位於「被移除的狀態」且使用這個流程的 issue
		return migrate(r, tx, in.Mapping, `w.id=$1 AND i.status_id=ANY($2)`, id, before)
	}))
}

type schemeDTO struct {
	TypeID     *int64 `json:"typeId"`
	WorkflowID int64  `json:"workflowId"`
}

func (s *server) getSchemes(w http.ResponseWriter, r *http.Request) error {
	p, err := s.projectFor(r.Context(), r, perm.Browse)
	if err != nil {
		return err
	}
	items, err := list[schemeDTO](s, r, `SELECT issue_type_id, workflow_id FROM workflow_schemes WHERE project_id=$1 ORDER BY issue_type_id NULLS FIRST`, p.ID)
	if err != nil {
		return err
	}
	return ok(w, items)
}

// putScheme 指定專案或類型使用的 workflow；workflowId 為 0 表示移除指定。
func (s *server) putScheme(w http.ResponseWriter, r *http.Request) error {
	p, err := s.projectFor(r.Context(), r, perm.Administer)
	if err != nil {
		return err
	}
	var in struct {
		TypeID     *int64
		WorkflowID int64
		Mapping    map[string]int64
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	return done(w, pgx.BeginFunc(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `DELETE FROM workflow_schemes WHERE project_id=$1 AND issue_type_id IS NOT DISTINCT FROM $2`, p.ID, in.TypeID); err != nil {
			return err
		}
		if in.WorkflowID != 0 {
			if in.TypeID != nil {
				var mine bool
				if err := tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM issue_types WHERE id=$1 AND project_id=$2)`, *in.TypeID, p.ID).Scan(&mine); err != nil {
					return err
				}
				if !mine {
					return badRequest("invalid_value", "field", "typeId")
				}
			}
			// 重建中尚未確認的流程沒有任何轉換，不可指定給專案
			var unconfirmed bool
			if err := tx.QueryRow(r.Context(), `SELECT draft IS NOT NULL AND jsonb_array_length(definition->'transitions')=0 FROM workflows WHERE id=$1`,
				in.WorkflowID).Scan(&unconfirmed); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if unconfirmed {
				return errCode(http.StatusConflict, "workflow_unverified")
			}
			if _, err := tx.Exec(r.Context(), `INSERT INTO workflow_schemes (project_id, issue_type_id, workflow_id) VALUES ($1,$2,$3)`, p.ID, in.TypeID, in.WorkflowID); err != nil {
				return err
			}
		}
		// 只處理這個專案中適用流程因此改變的類型
		return migrate(r, tx, in.Mapping, `i.project_id=$1 AND CASE WHEN $2::bigint IS NULL
			THEN NOT EXISTS(SELECT 1 FROM workflow_schemes x WHERE x.project_id=i.project_id AND x.issue_type_id=i.type_id)
			ELSE i.type_id=$2 END`, p.ID, in.TypeID)
	}))
}
