package api

import (
	"net/http"

	"github.com/linuxxunil/oh-my-jira/internal/importer"
)

// 匯入由 worker 執行（只有 worker 持有服務權杖）；API 只排入批次並查詢結果。

func (s *server) importer() *importer.Service { return &importer.Service{Pool: s.Pool} }

func (s *server) listImports(w http.ResponseWriter, r *http.Request) error {
	runs, err := s.importer().Runs(r.Context())
	if err != nil {
		return err
	}
	return ok(w, map[string]any{"configured": s.Cfg.HQBaseURL != "", "runs": runs})
}

func (s *server) requestImport(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Mode     string
		Projects []string
		Jql      string
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if s.Cfg.HQBaseURL == "" {
		return errCode(http.StatusServiceUnavailable, "hq_not_configured")
	}
	if in.Mode != "preview" && in.Mode != "import" && in.Mode != "workflow" {
		return badRequest("invalid_value", "field", "mode")
	}
	if _, err := importer.Scope(in.Projects, in.Jql); err != nil {
		return badRequest(err.Error())
	}
	id, err := s.importer().Request(r.Context(), currentUser(r).ID, in.Mode, in.Projects, in.Jql)
	if err != nil {
		return err
	}
	return created(w, id, nil)
}

func (s *server) importItems(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	items, err := s.importer().Items(r.Context(), id)
	if err != nil {
		return err
	}
	if items == nil {
		items = []importer.Item{}
	}
	return ok(w, items)
}
