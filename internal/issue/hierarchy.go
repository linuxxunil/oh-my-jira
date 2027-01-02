package issue

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/linuxxunil/oh-my-jira/internal/perm"
	"github.com/linuxxunil/oh-my-jira/internal/store"
	"github.com/linuxxunil/oh-my-jira/internal/workflow"
)

// initialStatus 是新 issue 的起始狀態（依適用的 workflow）。
func initialStatus(ctx context.Context, tx pgx.Tx, projectID, typeID int64) (int64, error) {
	_, def, err := workflow.For(ctx, tx, projectID, typeID)
	return def.Initial, err
}

// checkParent 驗證父子關係：類型相容、有權瀏覽、不形成循環。
func (s *Service) checkParent(ctx context.Context, db store.DBTX, a Actor, child Issue, field string, parentID int64) error {
	if parentID == child.ID {
		return &FieldError{"hierarchy_cycle", field}
	}
	var projectID int64
	var kind string
	err := db.QueryRow(ctx, `SELECT i.project_id, t.kind FROM issues i JOIN issue_types t ON t.id=i.type_id WHERE i.id=$1`, parentID).Scan(&projectID, &kind)
	if isNoRows(err) || (err == nil && !a.Perms.Can(projectID, perm.Browse)) {
		return &FieldError{"invalid_value", field}
	}
	if err != nil {
		return err
	}
	switch field {
	case "parentId":
		if child.TypeKind != "subtask" || kind == "subtask" || projectID != child.ProjectID {
			return &FieldError{"invalid_parent", field}
		}
	case "epicId":
		if child.TypeKind != "standard" || kind != "epic" {
			return &FieldError{"invalid_parent", field}
		}
	}
	cycle, err := IsAncestor(ctx, db, child.ID, parentID)
	if err != nil {
		return err
	}
	if cycle {
		return &FieldError{"hierarchy_cycle", field}
	}
	return nil
}

// IsAncestor 回傳 ancestor 是否位於 of 的上層（沿 Sub-task、Epic Link、Parent Link）。
func IsAncestor(ctx context.Context, db store.DBTX, ancestor, of int64) (bool, error) {
	var found bool
	err := db.QueryRow(ctx, `WITH RECURSIVE up(id) AS (
		SELECT $2::bigint
		UNION
		SELECT p.pid FROM up JOIN issues i ON i.id = up.id
		  CROSS JOIN LATERAL (VALUES (i.parent_id), (i.epic_id), (i.parent_link_id)) p(pid)
		WHERE p.pid IS NOT NULL
	) SELECT EXISTS(SELECT 1 FROM up WHERE id = $1)`, ancestor, of).Scan(&found)
	return found, err
}
