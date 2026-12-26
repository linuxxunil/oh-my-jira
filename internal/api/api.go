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

	"github.com/linuxxunil/oh-my-jira/internal/auth"
	"github.com/linuxxunil/oh-my-jira/internal/config"
	"github.com/linuxxunil/oh-my-jira/internal/hq"
	"github.com/linuxxunil/oh-my-jira/internal/secret"
	"github.com/linuxxunil/oh-my-jira/internal/store"
	"github.com/linuxxunil/oh-my-jira/internal/web"
)

type Deps struct {
	Cfg    config.Config
	Pool   *pgxpool.Pool
	Auth   *auth.Service
	Sealer *secret.Sealer // nil 表示未設定公鑰，不能登錄權杖
	HQ     *hq.Client     // nil 表示未設定總部網址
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
	r.Handle("/*", web.Handler())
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
	r.Get("/projects", h(s.listProjects))
	r.With(requireAdmin).Post("/projects", h(s.createProject))
	r.Get("/projects/{key}", h(s.getProject))
	r.Get("/projects/{key}/actors", h(s.listActors))
	r.Post("/projects/{key}/actors", h(s.addActor))
	r.Delete("/projects/{key}/actors/{id}", h(s.removeActor))

	r.Route("/admin", func(r chi.Router) {
		r.Use(requireAdmin)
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
