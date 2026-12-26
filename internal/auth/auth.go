// Package auth 處理登入、工作階段與帳號。
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"github.com/linuxxunil/oh-my-jira/internal/store"
)

var (
	ErrLocked          = errors.New("account_locked")
	ErrNameTaken       = errors.New("name_taken")
	ErrLastLocalAdmin  = errors.New("last_local_admin")
	ErrWeakPassword    = errors.New("weak_password")
	ErrMappingConflict = errors.New("mapping_conflict")
)

const (
	SessionTTL   = 12 * time.Hour
	maxFailures  = 5
	lockDuration = 5 * time.Minute
)

type Service struct {
	Pool *pgxpool.Pool
	LDAP LDAPConfig // URL 空白代表只有本地帳號能登入

	mu       sync.Mutex
	failures map[string][]time.Time
}

func (s *Service) q() *store.Queries { return store.New(s.Pool) }

func (s *Service) locked(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	var recent []time.Time
	for _, t := range s.failures[name] {
		if time.Since(t) < lockDuration {
			recent = append(recent, t)
		}
	}
	if s.failures == nil {
		s.failures = map[string][]time.Time{}
	}
	s.failures[name] = recent
	return len(recent) >= maxFailures
}

func (s *Service) fail(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failures == nil {
		s.failures = map[string][]time.Time{}
	}
	s.failures[name] = append(s.failures[name], time.Now())
}

// Login 驗證帳密並建立工作階段，回傳 cookie 值。
func (s *Service) Login(ctx context.Context, username, password string) (string, store.User, error) {
	name := strings.ToLower(strings.TrimSpace(username))
	if s.locked(name) {
		return "", store.User{}, ErrLocked
	}
	user, err := s.authenticate(ctx, name, password)
	if err != nil {
		if errors.Is(err, ErrInvalidCredentials) {
			s.fail(name)
		}
		return "", store.User{}, err
	}
	if !user.Active {
		return "", store.User{}, ErrAccountDisabled
	}
	s.mu.Lock()
	delete(s.failures, name)
	s.mu.Unlock()
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", store.User{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256([]byte(token))
	if err := s.q().CreateSession(ctx, store.CreateSessionParams{TokenHash: sum[:], UserID: user.ID, ExpiresAt: time.Now().Add(SessionTTL)}); err != nil {
		return "", store.User{}, err
	}
	return token, user, nil
}

func (s *Service) authenticate(ctx context.Context, name, password string) (store.User, error) {
	q := s.q()
	existing, err := q.UserByUsername(ctx, name)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return existing, err
	}
	found := err == nil
	if found && existing.Kind == "local" {
		if existing.PasswordHash == nil || bcrypt.CompareHashAndPassword([]byte(*existing.PasswordHash), []byte(password)) != nil {
			return existing, ErrInvalidCredentials
		}
		return existing, nil
	}
	if s.LDAP.URL == "" {
		return existing, ErrInvalidCredentials
	}
	lu, err := s.LDAP.Authenticate(name, password)
	if err != nil {
		return existing, err
	}
	if found && existing.Kind == "ldap" {
		if !existing.Active {
			return existing, ErrAccountDisabled
		}
		existing.DisplayName, existing.Email = lu.DisplayName, lu.Email
		return existing, q.UpdateLDAPProfile(ctx, store.UpdateLDAPProfileParams{ID: existing.ID, DisplayName: lu.DisplayName, Email: lu.Email})
	}
	login := strings.ToLower(lu.Login)
	// 同名佔位帳號：匯入的資料自然歸到本人。
	placeholder, err := q.UserByHQName(ctx, &login)
	switch {
	case err == nil && placeholder.Kind == "placeholder":
		return q.ActivatePlaceholder(ctx, store.ActivatePlaceholderParams{ID: placeholder.ID, Username: login, DisplayName: lu.DisplayName, Email: lu.Email})
	case err != nil && !errors.Is(err, pgx.ErrNoRows):
		return placeholder, err
	}
	params := store.CreateUserParams{Username: login, DisplayName: lu.DisplayName, Email: lu.Email, Kind: "ldap", HqUsername: &login}
	if err == nil { // 總部名稱已指定給他人
		params.HqUsername = nil
	}
	return q.CreateUser(ctx, params)
}

// Session 依 cookie 值取得使用者。
func (s *Service) Session(ctx context.Context, token string) (store.User, error) {
	sum := sha256.Sum256([]byte(token))
	return s.q().SessionUser(ctx, sum[:])
}

func (s *Service) Logout(ctx context.Context, token string) error {
	sum := sha256.Sum256([]byte(token))
	return s.q().DeleteSession(ctx, sum[:])
}

// CreateLocalAdmin 建立備援管理員，已存在時重設密碼。
func (s *Service) CreateLocalAdmin(ctx context.Context, username, password string) error {
	if len(password) < 12 || len(password) > 72 {
		return ErrWeakPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	h := string(hash)
	existing, err := s.q().UserByUsername(ctx, username)
	if errors.Is(err, pgx.ErrNoRows) {
		_, err = s.q().CreateUser(ctx, store.CreateUserParams{Username: username, DisplayName: username, Kind: "local", PasswordHash: &h, IsAdmin: true})
		return err
	}
	if err != nil {
		return err
	}
	if existing.Kind != "local" {
		return ErrNameTaken
	}
	return s.q().SetUserPassword(ctx, store.SetUserPasswordParams{ID: existing.ID, PasswordHash: &h})
}

// SetActive 停用時一併結束工作階段；拒絕停用最後一個本地管理員。
func (s *Service) SetActive(ctx context.Context, id int64, active bool) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		u, err := q.UserByID(ctx, id)
		if err != nil {
			return err
		}
		if !active && u.Kind == "local" && u.IsAdmin && u.Active {
			n, err := q.CountActiveLocalAdmins(ctx)
			if err != nil {
				return err
			}
			if n <= 1 {
				return ErrLastLocalAdmin
			}
		}
		if err := q.SetUserActive(ctx, store.SetUserActiveParams{ID: id, Active: active}); err != nil {
			return err
		}
		if !active {
			return q.DeleteUserSessions(ctx, id)
		}
		return nil
	})
}

// CreatePlaceholder 建立不可登入的佔位帳號（匯入人員用）。
func (s *Service) CreatePlaceholder(ctx context.Context, hqName, displayName string) (store.User, error) {
	name := strings.ToLower(strings.TrimSpace(hqName))
	u, err := s.q().CreateUser(ctx, store.CreateUserParams{Username: name, DisplayName: displayName, Kind: "placeholder", HqUsername: &name})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return u, ErrNameTaken
	}
	return u, err
}

// MapHQ 把帳號對應到總部使用者名稱。名稱屬於佔位帳號時，把登入身分併入佔位帳號。
// 回傳最後保留的帳號 ID。
func (s *Service) MapHQ(ctx context.Context, userID int64, hqName string) (int64, error) {
	name := strings.ToLower(strings.TrimSpace(hqName))
	result := userID
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		u, err := q.UserByID(ctx, userID)
		if err != nil {
			return err
		}
		if name == "" {
			return q.SetHQName(ctx, store.SetHQNameParams{ID: userID, HqUsername: nil})
		}
		other, err := q.UserByHQName(ctx, &name)
		if errors.Is(err, pgx.ErrNoRows) {
			return q.SetHQName(ctx, store.SetHQNameParams{ID: userID, HqUsername: &name})
		}
		if err != nil {
			return err
		}
		if other.ID == userID {
			return nil
		}
		if other.Kind != "placeholder" || u.Kind != "ldap" {
			return ErrMappingConflict
		}
		if err := q.RetireUser(ctx, store.RetireUserParams{ID: u.ID, Column2: fmt.Sprint(other.ID)}); err != nil {
			return err
		}
		if _, err := q.ActivatePlaceholder(ctx, store.ActivatePlaceholderParams{ID: other.ID, Username: u.Username, DisplayName: u.DisplayName, Email: u.Email}); err != nil {
			return err
		}
		if err := q.MoveGroupMemberships(ctx, store.MoveGroupMembershipsParams{UserID: u.ID, Column2: other.ID}); err != nil {
			return err
		}
		if err := q.MoveProjectRoles(ctx, store.MoveProjectRolesParams{UserID: &u.ID, Column2: other.ID}); err != nil {
			return err
		}
		result = other.ID
		return q.DeleteUserSessions(ctx, u.ID)
	})
	return result, err
}
