package api

import (
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/linuxxunil/oh-my-jira/internal/issue"
	"github.com/linuxxunil/oh-my-jira/internal/jobs"
	"github.com/linuxxunil/oh-my-jira/internal/jql"
)

func (s *server) searchIssues(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Jql      string
		Cursor   string
		PageSize int
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if in.PageSize <= 0 || in.PageSize > 100 {
		in.PageSize = 50
	}
	if s.Search == nil {
		return errCode(http.StatusServiceUnavailable, "search_unavailable")
	}
	page, err := s.Search.Search(r.Context(), actor(r), in.Jql, in.Cursor, in.PageSize)
	if err != nil {
		return err
	}
	issues, err := issue.ByIDs(r.Context(), s.Pool, page.IDs)
	if err != nil {
		return err
	}
	if issues == nil {
		issues = []issue.Issue{}
	}
	return ok(w, map[string]any{"issues": issues, "total": page.Total, "totalCapped": page.TotalCapped, "next": page.Next})
}

type filterDTO struct {
	ID        int64   `json:"id"`
	OwnerID   int64   `json:"ownerId"`
	Owner     string  `json:"owner"`
	Name      string  `json:"name"`
	Jql       string  `json:"jql"`
	SharedAll bool    `json:"sharedAll"`
	GroupIDs  []int64 `json:"groupIds"`
	Projects  []int64 `json:"projectIds"`
	Favourite bool    `json:"favourite"`
}

// listFilters 回傳自己的與分享給自己的篩選器。
func (s *server) listFilters(w http.ResponseWriter, r *http.Request) error {
	u := currentUser(r)
	projects, admin := currentPerms(r).Projects("browse")
	items, err := list[filterDTO](s, r, `SELECT f.id, f.owner_id, o.display_name, f.name, f.jql, f.shared_all,
		ARRAY(SELECT group_id FROM filter_shares WHERE filter_id=f.id AND group_id IS NOT NULL ORDER BY 1),
		ARRAY(SELECT project_id FROM filter_shares WHERE filter_id=f.id AND project_id IS NOT NULL ORDER BY 1),
		EXISTS(SELECT 1 FROM filter_favourites v WHERE v.filter_id=f.id AND v.user_id=$1)
		FROM filters f JOIN users o ON o.id=f.owner_id
		WHERE f.owner_id=$1 OR f.shared_all OR EXISTS(SELECT 1 FROM filter_shares s WHERE s.filter_id=f.id AND (
			s.group_id IN (SELECT group_id FROM group_members WHERE user_id=$1)
			OR (s.project_id IS NOT NULL AND ($3 OR s.project_id = ANY($2)))))
		ORDER BY f.name, f.id`, u.ID, projects, admin)
	if err != nil {
		return err
	}
	return ok(w, items)
}

func (s *server) saveFilter(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name, Jql  string
		SharedAll  bool
		GroupIDs   []int64
		ProjectIDs []int64
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return badRequest("required", "field", "name")
	}
	if _, err := jql.Parse(in.Jql); err != nil {
		return err
	}
	for _, p := range in.ProjectIDs {
		if !currentPerms(r).Can(p, "browse") {
			return errForbidden
		}
	}
	var id int64
	if r.Method == http.MethodPut {
		var err error
		if id, err = pathID(r, "id"); err != nil {
			return err
		}
	}
	err := pgx.BeginFunc(r.Context(), s.Pool, func(tx pgx.Tx) error {
		ctx := r.Context()
		if id == 0 {
			if err := tx.QueryRow(ctx, `INSERT INTO filters (owner_id, name, jql, shared_all) VALUES ($1,$2,$3,$4) RETURNING id`,
				currentUser(r).ID, in.Name, in.Jql, in.SharedAll).Scan(&id); err != nil {
				return err
			}
		} else {
			tag, err := tx.Exec(ctx, `UPDATE filters SET name=$2, jql=$3, shared_all=$4, updated_at=now() WHERE id=$1 AND (owner_id=$5 OR $6)`,
				id, in.Name, in.Jql, in.SharedAll, currentUser(r).ID, currentUser(r).IsAdmin)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return errNotFound
			}
			if _, err := tx.Exec(ctx, `DELETE FROM filter_shares WHERE filter_id=$1`, id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO filter_shares (filter_id, group_id) SELECT $1, unnest($2::bigint[])`, id, in.GroupIDs); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO filter_shares (filter_id, project_id) SELECT $1, unnest($2::bigint[])`, id, in.ProjectIDs)
		return err
	})
	if err != nil {
		return err
	}
	return ok(w, map[string]int64{"id": id})
}

func (s *server) deleteFilter(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var inUse bool
	if err := s.Pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM boards b JOIN filters f ON f.id=b.filter_id
		WHERE f.id=$1 AND (f.owner_id=$2 OR $3))`, id, currentUser(r).ID, currentUser(r).IsAdmin).Scan(&inUse); err != nil {
		return err
	}
	if inUse {
		return errCode(http.StatusConflict, "filter_in_use")
	}
	tag, err := s.Pool.Exec(r.Context(), `DELETE FROM filters WHERE id=$1 AND (owner_id=$2 OR $3)`, id, currentUser(r).ID, currentUser(r).IsAdmin)
	if err == nil && tag.RowsAffected() == 0 {
		return errNotFound
	}
	return done(w, err)
}

func (s *server) favourite(on bool) handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r, "id")
		if err != nil {
			return err
		}
		if on {
			_, err = s.Pool.Exec(r.Context(), `INSERT INTO filter_favourites VALUES ($1,$2) ON CONFLICT DO NOTHING`, currentUser(r).ID, id)
		} else {
			_, err = s.Pool.Exec(r.Context(), `DELETE FROM filter_favourites WHERE user_id=$1 AND filter_id=$2`, currentUser(r).ID, id)
		}
		return done(w, err)
	}
}

func (s *server) searchStatus(w http.ResponseWriter, r *http.Request) error {
	if s.Search == nil {
		return errCode(http.StatusServiceUnavailable, "search_unavailable")
	}
	st, err := s.Search.Status(r.Context())
	if err != nil {
		return err
	}
	return ok(w, st)
}

func (s *server) rebuildSearch(w http.ResponseWriter, r *http.Request) error {
	if s.Search == nil {
		return errCode(http.StatusServiceUnavailable, "search_unavailable")
	}
	return done(w, s.Search.RequestRebuild(r.Context()))
}

// backupStatus 回傳備份狀態；未啟用備份的環境回 expected=false。
func (s *server) backupStatus(w http.ResponseWriter, r *http.Request) error {
	if !s.Cfg.BackupExpected {
		return ok(w, map[string]any{"expected": false})
	}
	state, err := (&jobs.Backup{Pool: s.Pool}).State(r.Context())
	if err != nil {
		return err
	}
	return ok(w, map[string]any{"expected": true, "lastSuccess": state.LastSuccess, "overdue": state.Overdue})
}
