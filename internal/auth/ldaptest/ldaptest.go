// Package ldaptest 是模擬 AD 的最小 LDAP 伺服器，供測試與本機示範使用。
package ldaptest

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/jimlambrt/gldap"
)

const (
	BaseDN       = "OU=Users,DC=example,DC=test"
	BindDN       = "CN=svc,OU=Service,DC=example,DC=test"
	BindPassword = "svc-password"
)

type User struct {
	Login, Password, DisplayName, Email string
	Disabled                            bool
}

type Server struct {
	srv *gldap.Server
}

var sam = regexp.MustCompile(`(?i)\(sAMAccountName=([^)]*)\)`)

func dn(u User) string { return "CN=" + u.Login + "," + BaseDN }

// Start 在指定位址啟動伺服器。呼叫者用 Stop 停止。
func Start(addr string, users []User) (*Server, error) {
	srv, err := gldap.NewServer()
	if err != nil {
		return nil, err
	}
	mux, err := gldap.NewMux()
	if err != nil {
		return nil, err
	}
	if err := mux.Bind(func(w *gldap.ResponseWriter, r *gldap.Request) {
		res := r.NewBindResponse(gldap.WithResponseCode(gldap.ResultInvalidCredentials))
		defer func() { _ = w.Write(res) }()
		m, err := r.GetSimpleBindMessage()
		if err != nil {
			return
		}
		ok := m.UserName == BindDN && string(m.Password) == BindPassword
		for _, u := range users {
			ok = ok || (strings.EqualFold(m.UserName, dn(u)) && string(m.Password) == u.Password)
		}
		if ok {
			res.SetResultCode(gldap.ResultSuccess)
		}
	}); err != nil {
		return nil, err
	}
	if err := mux.Search(func(w *gldap.ResponseWriter, r *gldap.Request) {
		done := r.NewSearchDoneResponse(gldap.WithResponseCode(gldap.ResultSuccess))
		defer func() { _ = w.Write(done) }()
		m, err := r.GetSearchMessage()
		if err != nil {
			return
		}
		match := sam.FindStringSubmatch(m.Filter)
		if match == nil {
			return
		}
		for _, u := range users {
			if !strings.EqualFold(u.Login, match[1]) {
				continue
			}
			control := 512
			if u.Disabled {
				control = 514
			}
			entry := r.NewSearchResponseEntry(dn(u))
			entry.AddAttribute("sAMAccountName", []string{u.Login})
			entry.AddAttribute("displayName", []string{u.DisplayName})
			entry.AddAttribute("mail", []string{u.Email})
			entry.AddAttribute("userAccountControl", []string{fmt.Sprint(control)})
			_ = w.Write(entry)
		}
	}); err != nil {
		return nil, err
	}
	if err := mux.Unbind(func(*gldap.ResponseWriter, *gldap.Request) {}); err != nil {
		return nil, err
	}
	if err := srv.Router(mux); err != nil {
		return nil, err
	}
	s := &Server{srv: srv}
	go func() { _ = srv.Run(addr) }()
	return s, nil
}

func (s *Server) Stop() { _ = s.srv.Stop() }

// Ready 表示伺服器已開始接受連線。
func (s *Server) Ready() bool { return s.srv.Ready() }
