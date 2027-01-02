package auth

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"
)

var (
	ErrInvalidCredentials   = errors.New("invalid_credentials")
	ErrDirectoryUnavailable = errors.New("directory_unavailable")
	ErrAccountDisabled      = errors.New("account_disabled")
)

type LDAPConfig struct {
	URL, BindDN, BindPassword, BaseDN, UserFilter, LoginAttr string
	StartTLS, AllowPlaintext                                 bool
}

type LDAPUser struct{ Login, DisplayName, Email string }

// Authenticate 以查詢帳號找到使用者，再用其 DN 與密碼 bind 驗證。不保存密碼。
func (c LDAPConfig) Authenticate(login, password string) (LDAPUser, error) {
	var u LDAPUser
	if password == "" || login == "" {
		return u, ErrInvalidCredentials
	}
	parsed, err := url.Parse(c.URL)
	if err != nil {
		return u, fmt.Errorf("%w: %v", ErrDirectoryUnavailable, err)
	}
	if parsed.Scheme != "ldaps" && !c.StartTLS && !c.AllowPlaintext {
		return u, fmt.Errorf("%w: 未加密的 ldap:// 連線被拒絕", ErrDirectoryUnavailable)
	}
	tlsCfg := &tls.Config{ServerName: parsed.Hostname(), MinVersion: tls.VersionTLS12}
	conn, err := ldap.DialURL(c.URL, ldap.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}), ldap.DialWithTLSConfig(tlsCfg))
	if err != nil {
		return u, fmt.Errorf("%w: %v", ErrDirectoryUnavailable, err)
	}
	defer conn.Close()
	conn.SetTimeout(10 * time.Second)
	if c.StartTLS && parsed.Scheme != "ldaps" {
		if err := conn.StartTLS(tlsCfg); err != nil {
			return u, fmt.Errorf("%w: %v", ErrDirectoryUnavailable, err)
		}
	}
	if err := conn.Bind(c.BindDN, c.BindPassword); err != nil {
		return u, fmt.Errorf("%w: 查詢帳號無法登入: %v", ErrDirectoryUnavailable, err)
	}
	filter := strings.Replace(c.UserFilter, "%s", ldap.EscapeFilter(login), 1)
	res, err := conn.Search(ldap.NewSearchRequest(c.BaseDN, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 2, 10, false,
		filter, []string{c.LoginAttr, "displayName", "mail", "userAccountControl"}, nil))
	if err != nil {
		return u, fmt.Errorf("%w: %v", ErrDirectoryUnavailable, err)
	}
	if len(res.Entries) != 1 {
		return u, ErrInvalidCredentials
	}
	entry := res.Entries[0]
	if err := conn.Bind(entry.DN, password); err != nil {
		if ldap.IsErrorWithCode(err, ldap.LDAPResultInvalidCredentials) {
			return u, ErrInvalidCredentials
		}
		return u, fmt.Errorf("%w: %v", ErrDirectoryUnavailable, err)
	}
	if control, err := strconv.Atoi(entry.GetAttributeValue("userAccountControl")); err == nil && control&2 != 0 {
		return u, ErrAccountDisabled
	}
	u = LDAPUser{Login: entry.GetAttributeValue(c.LoginAttr), DisplayName: entry.GetAttributeValue("displayName"), Email: entry.GetAttributeValue("mail")}
	if u.Login == "" {
		u.Login = login
	}
	if u.DisplayName == "" {
		u.DisplayName = u.Login
	}
	return u, nil
}
