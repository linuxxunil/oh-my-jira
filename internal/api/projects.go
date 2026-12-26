package api

import (
	"context"
	"net/http"
	"regexp"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/linuxxunil/oh-my-jira/internal/perm"
	"github.com/linuxxunil/oh-my-jira/internal/store"
)

type projectDTO struct {
	ID          int64             `json:"id"`
	Key         string            `json:"key"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	LeadID      *int64            `json:"leadId"`
	Permissions []perm.Permission `json:"permissions"`
}

func toProject(p store.Project, set perm.Set) projectDTO {
	return projectDTO{p.ID, p.Key, p.Name, p.Description, p.LeadID, set.Of(p.ID)}
}

// projectFor 依網址的 key 取得專案。沒有瀏覽權限時回 404，不透露專案是否存在。
func (s *server) projectFor(ctx context.Context, r *http.Request, need perm.Permission) (store.Project, error) {
	p, err := s.q().ProjectByKey(ctx, chi.URLParam(r, "key"))
	if err != nil {
		return p, err
	}
	set := currentPerms(r)
	if !set.Can(p.ID, perm.Browse) {
		return p, errNotFound
	}
	if !set.Can(p.ID, need) {
		return p, errForbidden
	}
	return p, nil
}

func (s *server) listProjects(w http.ResponseWriter, r *http.Request) error {
	all, err := s.q().ListProjects(r.Context())
	if err != nil {
		return err
	}
	set := currentPerms(r)
	out := []projectDTO{}
	for _, p := range all {
		if set.Can(p.ID, perm.Browse) {
			out = append(out, toProject(p, set))
		}
	}
	return ok(w, out)
}

func (s *server) getProject(w http.ResponseWriter, r *http.Request) error {
	p, err := s.projectFor(r.Context(), r, perm.Browse)
	if err != nil {
		return err
	}
	return ok(w, toProject(p, currentPerms(r)))
}

var projectKey = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,19}$`)

type projectInput struct {
	Key         string
	Name        string
	Description string
	LeadID      *int64
}

func (s *server) createProject(w http.ResponseWriter, r *http.Request) error {
	var in projectInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	in.Key, in.Name = strings.ToUpper(strings.TrimSpace(in.Key)), strings.TrimSpace(in.Name)
	if !projectKey.MatchString(in.Key) {
		return badRequest("invalid_project_key")
	}
	if in.Name == "" {
		return badRequest("required", "field", "name")
	}
	p, err := s.createProjectRecord(r.Context(), in)
	if err != nil {
		return err
	}
	return ok(w, toProject(p, currentPerms(r)))
}

func (s *server) listRoles(w http.ResponseWriter, r *http.Request) error {
	roles, err := s.q().ListRoles(r.Context())
	if err != nil {
		return err
	}
	return ok(w, roles)
}

func (s *server) listActors(w http.ResponseWriter, r *http.Request) error {
	p, err := s.projectFor(r.Context(), r, perm.Browse)
	if err != nil {
		return err
	}
	actors, err := s.q().ListProjectActors(r.Context(), p.ID)
	if err != nil {
		return err
	}
	return ok(w, actors)
}

func (s *server) addActor(w http.ResponseWriter, r *http.Request) error {
	p, err := s.projectFor(r.Context(), r, perm.Administer)
	if err != nil {
		return err
	}
	var in struct {
		RoleID  int64
		UserID  *int64
		GroupID *int64
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if (in.UserID == nil) == (in.GroupID == nil) {
		return badRequest("invalid_actor")
	}
	if err := s.q().AddProjectActor(r.Context(), store.AddProjectActorParams{ProjectID: p.ID, RoleID: in.RoleID, UserID: in.UserID, GroupID: in.GroupID}); err != nil {
		return err
	}
	return noContent(w)
}

func (s *server) removeActor(w http.ResponseWriter, r *http.Request) error {
	p, err := s.projectFor(r.Context(), r, perm.Administer)
	if err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := s.q().RemoveProjectActor(r.Context(), store.RemoveProjectActorParams{ID: id, ProjectID: p.ID}); err != nil {
		return err
	}
	return noContent(w)
}

// createProjectRecord 建立專案與預設 issue 類型。
func (s *server) createProjectRecord(ctx context.Context, in projectInput) (store.Project, error) {
	var p store.Project
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var err error
		if p, err = store.New(tx).CreateProject(ctx, store.CreateProjectParams{Key: in.Key, Name: in.Name, Description: in.Description, LeadID: in.LeadID}); err != nil {
			return err
		}
		for _, t := range defaultTypes {
			if _, err := tx.Exec(ctx, `INSERT INTO issue_types (project_id, name, kind) VALUES ($1,$2,$3)`, p.ID, t.name, t.kind); err != nil {
				return err
			}
		}
		return nil
	})
	return p, err
}
