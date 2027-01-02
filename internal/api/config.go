package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/linuxxunil/oh-my-jira/internal/issue"
	"github.com/linuxxunil/oh-my-jira/internal/perm"
	"github.com/linuxxunil/oh-my-jira/internal/store"
)

type named struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type statusDTO struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Category string  `json:"category"`
	HQID     *string `json:"hqId"`
}

type linkTypeDTO struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Outward string `json:"outward"`
	Inward  string `json:"inward"`
}

func list[T any](s *server, r *http.Request, query string, args ...any) ([]T, error) {
	rows, err := s.Pool.Query(r.Context(), query, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[T])
	if out == nil {
		out = []T{}
	}
	return out, err
}

func (s *server) lookups(w http.ResponseWriter, r *http.Request) error {
	priorities, err := list[named](s, r, `SELECT id, name FROM priorities ORDER BY rank`)
	if err != nil {
		return err
	}
	resolutions, err := list[named](s, r, `SELECT id, name FROM resolutions ORDER BY position, id`)
	if err != nil {
		return err
	}
	statuses, err := list[statusDTO](s, r, `SELECT id, name, category, hq_id FROM statuses ORDER BY id`)
	if err != nil {
		return err
	}
	links, err := list[linkTypeDTO](s, r, `SELECT id, name, outward, inward FROM link_types ORDER BY name`)
	if err != nil {
		return err
	}
	fields, err := list[issue.CustomField](s, r, `SELECT id, name, type, options FROM custom_fields ORDER BY id`)
	if err != nil {
		return err
	}
	return ok(w, map[string]any{"priorities": priorities, "resolutions": resolutions, "statuses": statuses, "linkTypes": links, "customFields": fields})
}

type typeDTO struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type versionDTO struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Released    bool    `json:"released"`
	Archived    bool    `json:"archived"`
	ReleaseDate *string `json:"releaseDate"`
}

type componentDTO struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	LeadID      *int64 `json:"leadId"`
}

func (s *server) projectConfig(w http.ResponseWriter, r *http.Request) error {
	p, err := s.projectFor(r.Context(), r, perm.Browse)
	if err != nil {
		return err
	}
	types, err := list[typeDTO](s, r, `SELECT id, name, kind FROM issue_types WHERE project_id=$1 ORDER BY id`, p.ID)
	if err != nil {
		return err
	}
	components, err := list[componentDTO](s, r, `SELECT id, name, description, lead_id FROM components WHERE project_id=$1 ORDER BY name`, p.ID)
	if err != nil {
		return err
	}
	versions, err := list[versionDTO](s, r, `SELECT id, name, description, released, archived, to_char(release_date,'YYYY-MM-DD') FROM versions WHERE project_id=$1 ORDER BY position, id`, p.ID)
	if err != nil {
		return err
	}
	return ok(w, map[string]any{"types": types, "components": components, "versions": versions})
}

var defaultTypes = []struct{ name, kind string }{
	{"Epic", "epic"}, {"Story", "standard"}, {"Task", "standard"}, {"Bug", "standard"}, {"Sub-task", "subtask"},
}

func (s *server) updateProject(w http.ResponseWriter, r *http.Request) error {
	p, err := s.projectFor(r.Context(), r, perm.Administer)
	if err != nil {
		return err
	}
	var in struct {
		Name, Description string
		LeadID            *int64
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if strings.TrimSpace(in.Name) == "" {
		return badRequest("required", "field", "name")
	}
	return done(w, s.q().UpdateProject(r.Context(), store.UpdateProjectParams{ID: p.ID, Name: strings.TrimSpace(in.Name), Description: in.Description, LeadID: in.LeadID}))
}

func (s *server) addType(w http.ResponseWriter, r *http.Request) error {
	p, err := s.projectFor(r.Context(), r, perm.Administer)
	if err != nil {
		return err
	}
	var in struct{ Name, Kind string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if strings.TrimSpace(in.Name) == "" || !slices.Contains([]string{"epic", "standard", "subtask"}, in.Kind) {
		return badRequest("invalid_value", "field", "type")
	}
	var id int64
	if err := s.Pool.QueryRow(r.Context(), `INSERT INTO issue_types (project_id, name, kind) VALUES ($1,$2,$3) RETURNING id`, p.ID, strings.TrimSpace(in.Name), in.Kind).Scan(&id); err != nil {
		return err
	}
	return ok(w, map[string]int64{"id": id})
}

// saveComponent 新增（id 為 0）或修改元件。
func (s *server) saveComponent(w http.ResponseWriter, r *http.Request) error {
	p, err := s.projectFor(r.Context(), r, perm.Administer)
	if err != nil {
		return err
	}
	var in struct {
		Name, Description string
		LeadID            *int64
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return badRequest("required", "field", "name")
	}
	return s.saveRow(w, r, p.ID,
		`INSERT INTO components (project_id, name, description, lead_id) VALUES ($1,$2,$3,$4) RETURNING id`,
		`UPDATE components SET name=$3, description=$4, lead_id=$5 WHERE id=$2 AND project_id=$1 RETURNING id`,
		in.Name, in.Description, in.LeadID)
}

func (s *server) saveVersion(w http.ResponseWriter, r *http.Request) error {
	p, err := s.projectFor(r.Context(), r, perm.Administer)
	if err != nil {
		return err
	}
	var in struct {
		Name, Description  string
		Released, Archived bool
		ReleaseDate        *string
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return badRequest("required", "field", "name")
	}
	if in.ReleaseDate != nil && *in.ReleaseDate == "" {
		in.ReleaseDate = nil
	}
	return s.saveRow(w, r, p.ID,
		`INSERT INTO versions (project_id, name, description, released, archived, release_date, position)
		 VALUES ($1,$2,$3,$4,$5,$6::text::date, (SELECT coalesce(max(position),0)+1 FROM versions WHERE project_id=$1)) RETURNING id`,
		`UPDATE versions SET name=$3, description=$4, released=$5, archived=$6, release_date=$7::text::date WHERE id=$2 AND project_id=$1 RETURNING id`,
		in.Name, in.Description, in.Released, in.Archived, in.ReleaseDate)
}

func (s *server) saveRow(w http.ResponseWriter, r *http.Request, projectID int64, insert, update string, args ...any) error {
	var id int64
	var err error
	if raw := chi.URLParam(r, "id"); raw != "" {
		existing, e := strconv.ParseInt(raw, 10, 64)
		if e != nil {
			return errNotFound
		}
		err = s.Pool.QueryRow(r.Context(), update, append([]any{projectID, existing}, args...)...).Scan(&id)
	} else {
		err = s.Pool.QueryRow(r.Context(), insert, append([]any{projectID}, args...)...).Scan(&id)
	}
	if err != nil {
		return err
	}
	return ok(w, map[string]int64{"id": id})
}

func (s *server) getScreen(w http.ResponseWriter, r *http.Request) error {
	p, err := s.projectFor(r.Context(), r, perm.Browse)
	if err != nil {
		return err
	}
	kind := r.URL.Query().Get("kind")
	if !slices.Contains([]string{"create", "edit", "view"}, kind) {
		return badRequest("invalid_value", "field", "kind")
	}
	typeID, _ := strconv.ParseInt(r.URL.Query().Get("typeId"), 10, 64)
	fields, err := issue.Screen(r.Context(), s.Pool, p.ID, typeID, kind)
	if err != nil {
		return err
	}
	return ok(w, fields)
}

func (s *server) putScreen(w http.ResponseWriter, r *http.Request) error {
	p, err := s.projectFor(r.Context(), r, perm.Administer)
	if err != nil {
		return err
	}
	var in struct {
		TypeID *int64
		Kind   string
		Fields []issue.ScreenField
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	for _, f := range in.Fields {
		if !slices.Contains(issue.SystemFields, f.Field) && !strings.HasPrefix(f.Field, "cf_") {
			return badRequest("unknown_field", "field", f.Field)
		}
	}
	raw, err := json.Marshal(in.Fields)
	if err != nil {
		return err
	}
	if _, err := s.Pool.Exec(r.Context(), `INSERT INTO screens (project_id, issue_type_id, kind, fields) VALUES ($1,$2,$3,$4)
		ON CONFLICT (project_id, issue_type_id, kind) DO UPDATE SET fields = EXCLUDED.fields`, p.ID, in.TypeID, in.Kind, raw); err != nil {
		return err
	}
	return noContent(w)
}

func (s *server) addCustomField(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name, Type string
		Options    []issue.Option
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if strings.TrimSpace(in.Name) == "" {
		return badRequest("required", "field", "name")
	}
	if in.Options == nil {
		in.Options = []issue.Option{}
	}
	raw, err := json.Marshal(in.Options)
	if err != nil {
		return err
	}
	var id int64
	if err := s.Pool.QueryRow(r.Context(), `INSERT INTO custom_fields (name, type, options) VALUES ($1,$2,$3) RETURNING id`, strings.TrimSpace(in.Name), in.Type, raw).Scan(&id); err != nil {
		return err
	}
	return ok(w, map[string]int64{"id": id})
}
