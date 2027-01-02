package api

import (
	"context"
	"net/http"

	"github.com/linuxxunil/oh-my-jira/internal/perm"
	"github.com/linuxxunil/oh-my-jira/internal/store"
)

const cookieName = "ohj_session"

type ctxKey int

const (
	userKey ctxKey = iota
	permKey
)

func currentUser(r *http.Request) store.User { return r.Context().Value(userKey).(store.User) }
func currentPerms(r *http.Request) perm.Set  { return r.Context().Value(permKey).(perm.Set) }

// csrf 要求寫入請求帶自訂標頭；跨站表單無法加上它。
func csrf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("X-OHJ") == "" {
			writeJSON(w, http.StatusForbidden, errCode(http.StatusForbidden, "csrf"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) requireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(cookieName)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, errCode(http.StatusUnauthorized, "unauthenticated"))
			return
		}
		u, err := s.Auth.Session(r.Context(), c.Value)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, errCode(http.StatusUnauthorized, "unauthenticated"))
			return
		}
		perms, err := perm.Load(r.Context(), s.Pool, u)
		if err != nil {
			writeError(w, r, err)
			return
		}
		ctx := context.WithValue(context.WithValue(r.Context(), userKey, u), permKey, perms)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !currentUser(r).IsAdmin {
			writeJSON(w, http.StatusForbidden, errForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
