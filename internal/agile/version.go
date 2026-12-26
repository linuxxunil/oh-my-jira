package agile

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/linuxxunil/oh-my-jira/internal/issue"
	"github.com/linuxxunil/oh-my-jira/internal/perm"
)

type VersionProgress struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Released    bool    `json:"released"`
	Archived    bool    `json:"archived"`
	ReleaseDate *string `json:"releaseDate"`
	Total       int     `json:"total"`
	Done        int     `json:"done"`
}

// Versions 回傳版本與以 fix version 計算的進度。
func (s *Service) Versions(ctx context.Context, projectID int64) ([]VersionProgress, error) {
	rows, err := s.Pool.Query(ctx, `SELECT v.id, v.name::text, v.description, v.released, v.archived, to_char(v.release_date,'YYYY-MM-DD'),
		count(i.id), count(i.id) FILTER (WHERE st.category='done')
		FROM versions v LEFT JOIN issue_versions iv ON iv.version_id=v.id AND iv.kind='fix'
		LEFT JOIN issues i ON i.id=iv.issue_id AND NOT i.voided LEFT JOIN statuses st ON st.id=i.status_id
		WHERE v.project_id=$1 GROUP BY v.id ORDER BY v.position, v.id`, projectID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[VersionProgress])
}

// Release 發布版本。有未完成的 issue 時，moveTo 必須是 "keep" 或另一個版本 ID。
func (s *Service) Release(ctx context.Context, a issue.Actor, projectID, versionID int64, date string, moveTo json.RawMessage) error {
	if !a.Perms.Can(projectID, perm.Administer) {
		return ErrForbidden
	}
	var id int64
	err := s.Pool.QueryRow(ctx, `SELECT id FROM versions WHERE id=$1 AND project_id=$2 AND NOT released`, versionID, projectID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	rows, err := s.Pool.Query(ctx, `SELECT i.id FROM issue_versions iv JOIN issues i ON i.id=iv.issue_id JOIN statuses st ON st.id=i.status_id
		WHERE iv.version_id=$1 AND iv.kind='fix' AND st.category <> 'done' AND NOT i.voided`, versionID)
	if err != nil {
		return err
	}
	unfinished, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	if len(unfinished) > 0 && string(moveTo) != `"keep"` {
		target, err := strconv.ParseInt(string(moveTo), 10, 64)
		if err != nil || target == versionID {
			return &Error{Code: "version_unfinished", Count: len(unfinished)}
		}
		var ok bool
		if err := s.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM versions WHERE id=$1 AND project_id=$2 AND NOT released AND NOT archived)`, target, projectID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return &Error{Code: "invalid_value"}
		}
		issues, err := issue.ByIDs(ctx, s.Pool, unfinished)
		if err != nil {
			return err
		}
		for _, i := range issues {
			versions := slices.DeleteFunc(slices.Clone(i.FixVersionIDs), func(v int64) bool { return v == versionID || v == target })
			raw, err := json.Marshal(append(versions, target))
			if err != nil {
				return err
			}
			if _, err := s.Issues.Update(ctx, a, i.ID, issue.UpdateInput{Changes: map[string]json.RawMessage{"fixVersionIds": raw}}); err != nil {
				return err
			}
		}
	}
	_, err = s.Pool.Exec(ctx, `UPDATE versions SET released=true, release_date=coalesce(nullif($2,'')::date, release_date, current_date) WHERE id=$1`, versionID, date)
	return err
}
