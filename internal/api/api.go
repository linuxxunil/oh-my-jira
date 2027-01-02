// Package api 提供 HTTP API 與前端靜態檔。
package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/linuxxunil/oh-my-jira/internal/agile"
	"github.com/linuxxunil/oh-my-jira/internal/auth"
	"github.com/linuxxunil/oh-my-jira/internal/config"
	"github.com/linuxxunil/oh-my-jira/internal/hq"
	"github.com/linuxxunil/oh-my-jira/internal/issue"
	"github.com/linuxxunil/oh-my-jira/internal/search"
	"github.com/linuxxunil/oh-my-jira/internal/secret"
	"github.com/linuxxunil/oh-my-jira/internal/store"
	"github.com/linuxxunil/oh-my-jira/internal/structure"
	"github.com/linuxxunil/oh-my-jira/internal/web"
)

type Deps struct {
	Cfg        config.Config
	Pool       *pgxpool.Pool
	Auth       *auth.Service
	Sealer     *secret.Sealer // nil 表示未設定公鑰，不能登錄權杖
	HQ         *hq.Client     // nil 表示未設定總部網址
	Issues     *issue.Service
	Search     *search.Service
	Structures *structure.Service
	Agile      *agile.Service
}

type server struct{ Deps }

func (s *server) q() *store.Queries { return store.New(s.Pool) }

// New 建立路由。
func New(d Deps) http.Handler {
	s := &server{d}
	r := chi.NewRouter()
	r.Use(middleware.Recoverer, securityHeaders)
	r.Get("/healthz", s.health)
	r.Route("/api", func(r chi.Router) {
		r.Use(csrf)
		r.Get("/meta", s.meta)
		r.Post("/login", h(s.login))
		r.Post("/logout", h(s.logout))
		r.NotFound(func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusNotFound, errNotFound) })
		r.Group(func(r chi.Router) {
			r.Use(s.requireUser)
			s.routes(r)
		})
	})
	// 只壓縮靜態檔（API 回應含使用者資料，不在此壓縮）
	r.With(middleware.Compress(5)).Handle("/*", web.Handler())
	return r
}

// routes 是需要登入的端點。
func (s *server) routes(r chi.Router) {
	r.Get("/me", h(s.me))
	r.Put("/me/locale", h(s.setLocale))
	r.Get("/me/hq-token", h(s.getToken))
	r.Put("/me/hq-token", h(s.putToken))
	r.Delete("/me/hq-token", h(s.deleteToken))
	r.Get("/users", h(s.searchUsers))
	r.Get("/roles", h(s.listRoles))
	r.Get("/groups", h(s.listGroups))
	r.Get("/projects", h(s.listProjects))
	r.With(requireAdmin).Post("/projects", h(s.createProject))
	r.Get("/projects/{key}", h(s.getProject))
	r.Get("/projects/{key}/actors", h(s.listActors))
	r.Post("/projects/{key}/actors", h(s.addActor))
	r.Delete("/projects/{key}/actors/{id}", h(s.removeActor))

	r.Get("/lookups", h(s.lookups))
	r.Put("/projects/{key}", h(s.updateProject))
	r.Get("/projects/{key}/config", h(s.projectConfig))
	r.Post("/projects/{key}/types", h(s.addType))
	r.Post("/projects/{key}/components", h(s.saveComponent))
	r.Put("/projects/{key}/components/{id}", h(s.saveComponent))
	r.Post("/projects/{key}/versions", h(s.saveVersion))
	r.Put("/projects/{key}/versions/{id}", h(s.saveVersion))
	r.Get("/projects/{key}/screens", h(s.getScreen))
	r.Put("/projects/{key}/screens", h(s.putScreen))
	r.With(requireAdmin).Post("/admin/custom-fields", h(s.addCustomField))

	r.Post("/issues", h(s.createIssue))
	r.Get("/issues/{key}", h(s.getIssue))
	r.Patch("/issues/{key}", h(s.updateIssue))
	r.Delete("/issues/{key}", h(s.deleteIssue))
	r.Get("/issues/{key}/history", s.onIssue(s.history))
	r.Post("/issues/{key}/void", s.onIssue(s.voidIssue))
	r.Post("/issues/{key}/comments", s.onIssue(s.addComment))
	r.Put("/issues/{key}/comments/{id}", s.onIssue(s.editComment))
	r.Delete("/issues/{key}/comments/{id}", s.onIssue(s.deleteContent("comment")))
	r.Post("/issues/{key}/attachments", s.onIssue(s.addAttachment))
	r.Delete("/issues/{key}/attachments/{id}", s.onIssue(s.deleteContent("attachment")))
	r.Get("/attachments/{id}", h(s.getAttachment))
	r.Post("/issues/{key}/worklogs", s.onIssue(s.addWorklog))
	r.Delete("/issues/{key}/worklogs/{id}", s.onIssue(s.deleteContent("worklog")))
	r.Post("/issues/{key}/links", s.onIssue(s.addLink))
	r.Delete("/issues/{key}/links/{id}", s.onIssue(s.deleteContent("link")))
	r.Post("/issues/{key}/remote-links", s.onIssue(s.addRemoteLink))
	r.Delete("/issues/{key}/remote-links/{id}", s.onIssue(s.deleteContent("remoteLink")))
	r.Put("/issues/{key}/watch", s.onIssue(s.watch(true)))
	r.Delete("/issues/{key}/watch", s.onIssue(s.watch(false)))
	r.Put("/issues/{key}/vote", s.onIssue(s.vote(true)))
	r.Delete("/issues/{key}/vote", s.onIssue(s.vote(false)))
	r.Post("/render", h(s.render))

	r.Get("/issue-picker", h(s.pickIssues))
	r.Get("/boards", h(s.listBoards))
	r.Post("/boards", h(s.createBoard))
	r.Get("/boards/{id}", h(s.withID(s.getBoard)))
	r.Put("/boards/{id}", h(s.withID(s.updateBoard)))
	r.Delete("/boards/{id}", h(s.withID(s.deleteBoard)))
	r.Get("/boards/{id}/backlog", h(s.withID(s.getBacklog)))
	r.Post("/boards/{id}/sprints", h(s.withID(s.createSprint)))
	r.Put("/sprints/{id}", h(s.withID(s.updateSprint)))
	r.Get("/sprints/{id}/burndown", h(s.withID(s.burndown)))
	r.Delete("/sprints/{id}", h(s.withID(s.deleteSprint)))
	r.Post("/sprints/{id}/start", h(s.withID(s.startSprint)))
	r.Post("/sprints/{id}/complete", h(s.withID(s.completeSprint)))
	r.Put("/issues/{key}/schedule", s.onIssue(s.schedule))
	r.Get("/projects/{key}/version-progress", h(s.versionProgress))
	r.Post("/projects/{key}/versions/{id}/release", h(s.releaseVersion))
	r.Get("/structures", h(s.listStructures))
	r.Post("/structures", h(s.saveStructure))
	r.Get("/structures/{id}", h(s.structureRoute(s.getStructure)))
	r.Put("/structures/{id}", h(s.saveStructure))
	r.Delete("/structures/{id}", h(s.structureRoute(s.deleteStructure)))
	r.Post("/structures/{id}/nodes", h(s.structureRoute(s.addNode)))
	r.Put("/structures/{id}/nodes/{nodeId}", h(s.structureRoute(s.editNode)))
	r.Delete("/structures/{id}/nodes/{nodeId}", h(s.structureRoute(s.removeNode)))
	r.Post("/structures/{id}/move", h(s.structureRoute(s.moveRow)))
	r.Get("/structures/{id}/history", h(s.structureRoute(s.structureHistory)))
	r.Post("/structures/{id}/undo", h(s.structureRoute(s.undoStructure)))
	r.Get("/structure-views", h(s.listViews))
	r.Post("/structure-views", h(s.saveView))
	r.Delete("/structure-views/{id}", h(s.deleteView))
	r.Post("/search", h(s.searchIssues))
	r.Get("/search/export", h(s.exportCSV))
	r.Post("/bulk", h(s.bulkChange))
	r.Get("/filters", h(s.listFilters))
	r.Post("/filters", h(s.saveFilter))
	r.Put("/filters/{id}", h(s.saveFilter))
	r.Delete("/filters/{id}", h(s.deleteFilter))
	r.Put("/filters/{id}/favourite", h(s.favourite(true)))
	r.Delete("/filters/{id}/favourite", h(s.favourite(false)))

	r.Get("/issues/{key}/transitions", s.onIssue(s.getTransitions))
	r.Post("/issues/{key}/transitions", s.onIssue(s.doTransition))
	r.Get("/projects/{key}/workflows", h(s.getSchemes))
	r.Put("/projects/{key}/workflows", h(s.putScheme))
	r.Get("/workflows", h(s.listWorkflows))

	r.Get("/notifications", h(s.notifications))
	r.Post("/notifications/read", h(s.readNotifications))
	r.Get("/me/notify-prefs", h(s.getPrefs))
	r.Put("/me/notify-prefs", h(s.putPrefs))

	r.Route("/admin", func(r chi.Router) {
		r.Use(requireAdmin)
		r.Get("/backup", h(s.backupStatus))
		r.Get("/imports", h(s.listImports))
		r.Post("/imports", h(s.requestImport))
		r.Get("/imports/{id}", h(s.importItems))
		r.Get("/conflicts", h(s.listConflicts))
		r.Post("/conflicts", h(s.resolveConflict))
		r.Get("/writeback", h(s.writebackStatus))
		r.Put("/writeback", h(s.pauseWriteback))
		r.Put("/writeback/projects/{key}", h(s.setProjectWriteback))
		r.Delete("/writeback/creates/{key}", h(s.resetCreate))
		r.Get("/search", h(s.searchStatus))
		r.Post("/search/rebuild", h(s.rebuildSearch))
		r.Post("/statuses", h(s.addStatus))
		r.Post("/workflows", h(s.createWorkflow))
		r.Put("/workflows/{id}/draft", h(s.saveDraft))
		r.Delete("/workflows/{id}/draft", h(s.discardDraft))
		r.Post("/workflows/{id}/publish", h(s.publishWorkflow))
		r.Get("/users", h(s.adminUsers))
		r.Post("/users/placeholder", h(s.adminPlaceholder))
		r.Post("/users/{id}/active", h(s.adminActive))
		r.Post("/users/{id}/admin", h(s.adminSetAdmin))
		r.Post("/users/{id}/hq-mapping", h(s.adminHQMapping))
		r.Get("/groups", h(s.listGroups))
		r.Post("/groups", h(s.createGroup))
		r.Post("/groups/{id}/members/{userId}", h(s.groupMember(true)))
		r.Delete("/groups/{id}/members/{userId}", h(s.groupMember(false)))
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if err := s.Pool.Ping(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"database": "down"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *server) meta(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"env": string(s.Cfg.Env)})
}
