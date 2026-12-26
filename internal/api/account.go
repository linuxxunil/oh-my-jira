package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/linuxxunil/oh-my-jira/internal/auth"
	"github.com/linuxxunil/oh-my-jira/internal/store"
)

type userDTO struct {
	ID          int64   `json:"id"`
	Username    string  `json:"username"`
	DisplayName string  `json:"displayName"`
	Email       string  `json:"email"`
	Kind        string  `json:"kind"`
	IsAdmin     bool    `json:"isAdmin"`
	Active      bool    `json:"active"`
	HQUsername  *string `json:"hqUsername"`
	Locale      string  `json:"locale"`
}

func toUser(u store.User) userDTO {
	return userDTO{u.ID, u.Username, u.DisplayName, u.Email, u.Kind, u.IsAdmin, u.Active, u.HqUsername, u.Locale}
}

func (s *server) login(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Username, Password string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	token, user, err := s.Auth.Login(r.Context(), in.Username, in.Password)
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", HttpOnly: true,
		Secure: s.Cfg.CookieSecure, SameSite: http.SameSiteLaxMode, MaxAge: int(auth.SessionTTL.Seconds())})
	return ok(w, toUser(user))
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) error {
	if c, err := r.Cookie(cookieName); err == nil {
		if err := s.Auth.Logout(r.Context(), c.Value); err != nil {
			return err
		}
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Path: "/", MaxAge: -1, HttpOnly: true, Secure: s.Cfg.CookieSecure})
	return noContent(w)
}

func (s *server) me(w http.ResponseWriter, r *http.Request) error {
	return ok(w, toUser(currentUser(r)))
}

func (s *server) setLocale(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Locale string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if in.Locale != "zh-TW" && in.Locale != "en" {
		return badRequest("invalid_locale")
	}
	if err := s.q().SetUserLocale(r.Context(), store.SetUserLocaleParams{ID: currentUser(r).ID, Locale: in.Locale}); err != nil {
		return err
	}
	return noContent(w)
}

// searchUsers 供指派人、提及等挑選欄位使用。
func (s *server) searchUsers(w http.ResponseWriter, r *http.Request) error {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	users, err := s.q().ListUsers(r.Context())
	if err != nil {
		return err
	}
	type brief struct {
		ID          int64  `json:"id"`
		Username    string `json:"username"`
		DisplayName string `json:"displayName"`
	}
	out := []brief{}
	for _, u := range users {
		if !u.Active && u.Kind != "placeholder" {
			continue
		}
		if q == "" || strings.Contains(strings.ToLower(u.Username), q) || strings.Contains(strings.ToLower(u.DisplayName), q) {
			out = append(out, brief{u.ID, u.Username, u.DisplayName})
			if len(out) == 50 {
				break
			}
		}
	}
	return ok(w, out)
}

// --- 個人總部權杖 ---

type tokenDTO struct {
	Set       bool       `json:"set"`
	Masked    string     `json:"masked,omitempty"`
	ExpiresAt string     `json:"expiresAt,omitempty"`
	Status    string     `json:"status,omitempty"`
	CheckedAt *time.Time `json:"checkedAt,omitempty"`
}

func (s *server) getToken(w http.ResponseWriter, r *http.Request) error {
	t, err := s.q().HQToken(r.Context(), currentUser(r).ID)
	if isNoRows(err) {
		return ok(w, tokenDTO{})
	}
	if err != nil {
		return err
	}
	return ok(w, tokenDTO{true, "••••" + t.Last4, t.ExpiresAt.Time.Format(time.DateOnly), t.Status, t.CheckedAt})
}

func (s *server) putToken(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Token, ExpiresAt string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if s.Sealer == nil {
		return errCode(http.StatusServiceUnavailable, "token_storage_unconfigured")
	}
	in.Token = strings.TrimSpace(in.Token)
	expires, err := time.Parse(time.DateOnly, in.ExpiresAt)
	if err != nil || len(in.Token) < 8 {
		return badRequest("invalid_token_input")
	}
	status := "unverified"
	var checked *time.Time
	if s.HQ != nil {
		if _, err := s.HQ.Myself(r.Context(), in.Token); err != nil {
			return badRequest("token_rejected")
		}
		now := time.Now()
		status, checked = "valid", &now
	}
	user := currentUser(r)
	sealed, err := s.Sealer.Seal(user.ID, in.Token)
	if err != nil {
		return err
	}
	if err := s.q().UpsertHQToken(r.Context(), store.UpsertHQTokenParams{UserID: user.ID, Ciphertext: sealed,
		Last4: in.Token[len(in.Token)-4:], ExpiresAt: pgtype.Date{Time: expires, Valid: true}, Status: status, CheckedAt: checked}); err != nil {
		return err
	}
	return s.getToken(w, r)
}

func (s *server) deleteToken(w http.ResponseWriter, r *http.Request) error {
	if err := s.q().DeleteHQToken(r.Context(), currentUser(r).ID); err != nil {
		return err
	}
	return noContent(w)
}
