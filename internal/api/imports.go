package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/linuxxunil/oh-my-jira/internal/config"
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
	if !slices.Contains([]string{"preview", "import", "merge", "workflow", "push_preview", "push"}, in.Mode) {
		return badRequest("invalid_value", "field", "mode")
	}
	if _, err := importer.Scope(in.Projects, in.Jql); err != nil {
		return badRequest(err.Error())
	}
	if in.Mode == "push" {
		if err := s.pushAllowed(r.Context(), in.Projects); err != nil {
			return err
		}
	}
	id, err := s.importer().Request(r.Context(), currentUser(r).ID, in.Mode, in.Projects, in.Jql)
	if err != nil {
		return err
	}
	return created(w, id, nil)
}

func (s *server) listConflicts(w http.ResponseWriter, r *http.Request) error {
	list, err := s.importer().Conflicts(r.Context())
	if err != nil {
		return err
	}
	return ok(w, list)
}

func (s *server) resolveConflict(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Key, Field, Choice string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if in.Choice != "hq" && in.Choice != "local" {
		return badRequest("invalid_value", "field", "choice")
	}
	err := s.importer().Resolve(r.Context(), currentUser(r).ID, in.Key, in.Field, in.Choice)
	if errors.Is(err, pgx.ErrNoRows) {
		return errNotFound
	}
	return done(w, err)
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

// pushAllowed 讓不可能成功的回寫直接回報原因；worker 執行時會再檢查一次。
func (s *server) pushAllowed(ctx context.Context, projects []string) error {
	switch {
	case s.Cfg.Env == config.Dev:
		return errCode(http.StatusConflict, "writeback_dev")
	case !s.Cfg.HQWrite:
		return errCode(http.StatusConflict, "writeback_off")
	}
	var paused bool
	var enabled int
	if err := s.Pool.QueryRow(ctx, `SELECT paused OR EXISTS(SELECT 1 FROM app_state WHERE key='writeback_hold'),
		(SELECT count(*) FROM projects WHERE key=ANY($1) AND writeback AND writeback_env=$2) FROM hq_writeback`, projects, string(s.Cfg.Env)).
		Scan(&paused, &enabled); err != nil {
		return err
	}
	if paused {
		return errCode(http.StatusConflict, "writeback_paused")
	}
	if enabled != len(projects) {
		return errCode(http.StatusConflict, "project_writeback_off")
	}
	return nil
}

type writebackProject struct {
	Key       string  `json:"key"`
	Name      string  `json:"name"`
	Writeback bool    `json:"writeback"`
	Notify    *string `json:"notify"`
}

type pendingCreate struct {
	Key         string    `json:"key"`
	AttemptedAt time.Time `json:"attemptedAt"`
}

func (s *server) writebackStatus(w http.ResponseWriter, r *http.Request) error {
	var paused, hold bool
	var reason string
	if err := s.Pool.QueryRow(r.Context(), `SELECT paused, reason, EXISTS(SELECT 1 FROM app_state WHERE key='writeback_hold') FROM hq_writeback`).
		Scan(&paused, &reason, &hold); err != nil {
		return err
	}
	projects, err := list[writebackProject](s, r, `SELECT key, name, writeback AND writeback_env IS NOT DISTINCT FROM $1, writeback_notify FROM projects WHERE hq_id IS NOT NULL ORDER BY key`, string(s.Cfg.Env))
	if err != nil {
		return err
	}
	pending, err := list[pendingCreate](s, r, `SELECT i.key, c.attempted_at FROM hq_creates c JOIN issues i ON i.id=c.issue_id ORDER BY i.id`)
	if err != nil {
		return err
	}
	ops := s.Cfg.HQVerifiedOps
	if ops == nil {
		ops = []string{}
	}
	return ok(w, map[string]any{"env": s.Cfg.Env, "enabled": s.Cfg.Env != config.Dev && s.Cfg.HQWrite, "verifiedOps": ops,
		"paused": paused, "restoreHold": hold, "reason": reason, "projects": projects, "unconfirmed": pending})
}

func (s *server) pauseWriteback(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Paused bool
		// ReleaseHold 表示管理員已在備份還原後對過帳
		ReleaseHold bool
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if in.ReleaseHold {
		_, err := s.Pool.Exec(r.Context(), `DELETE FROM app_state WHERE key='writeback_hold'`)
		return done(w, err)
	}
	reason := ""
	if in.Paused {
		reason = "管理員 " + currentUser(r).Username + " 手動暫停"
	}
	_, err := s.Pool.Exec(r.Context(), `UPDATE hq_writeback SET paused=$1, reason=$2`, in.Paused, reason)
	return done(w, err)
}

// setProjectWriteback 開啟專案回寫；必須同時確認通知信的處理方式。
func (s *server) setProjectWriteback(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Enabled bool
		Notify  string
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if in.Enabled && in.Notify != "suppress" && in.Notify != "accept" {
		return badRequest("required", "field", "notify")
	}
	var notify *string
	if in.Enabled {
		notify = &in.Notify
	}
	tag, err := s.Pool.Exec(r.Context(), `UPDATE projects SET writeback=$2, writeback_notify=$3, writeback_by=$4, writeback_at=now(), writeback_env=$5
		WHERE key=$1 AND hq_id IS NOT NULL`, chi.URLParam(r, "key"), in.Enabled, notify, currentUser(r).ID, string(s.Cfg.Env))
	if err == nil && tag.RowsAffected() == 0 {
		return errNotFound
	}
	return done(w, err)
}

// resetCreate 由管理員確認總部沒有該 issue 後，允許重新建立。
func (s *server) resetCreate(w http.ResponseWriter, r *http.Request) error {
	_, err := s.Pool.Exec(r.Context(), `DELETE FROM hq_creates WHERE issue_id=(SELECT id FROM issues WHERE key=$1)`, chi.URLParam(r, "key"))
	return done(w, err)
}
