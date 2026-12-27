package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/linuxxunil/oh-my-jira/internal/agile"
	"github.com/linuxxunil/oh-my-jira/internal/api"
	"github.com/linuxxunil/oh-my-jira/internal/auth"
	"github.com/linuxxunil/oh-my-jira/internal/auth/ldaptest"
	"github.com/linuxxunil/oh-my-jira/internal/config"
	"github.com/linuxxunil/oh-my-jira/internal/hq"
	"github.com/linuxxunil/oh-my-jira/internal/issue"
	"github.com/linuxxunil/oh-my-jira/internal/search"
	"github.com/linuxxunil/oh-my-jira/internal/secret"
	"github.com/linuxxunil/oh-my-jira/internal/structure"
	"github.com/linuxxunil/oh-my-jira/internal/testdb"
)

const adminPassword = "admin-password-1"

type env struct {
	t      *testing.T
	pool   *pgxpool.Pool
	auth   *auth.Service
	url    string
	opener *secret.Opener
	logs   *syncBuffer
	search *search.Service
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func freeAddr(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func startLDAP(t *testing.T) string {
	addr := freeAddr(t)
	srv, err := ldaptest.Start(addr, []ldaptest.User{
		{Login: "amy", Password: "amy-pass", DisplayName: "Amy Lin", Email: "amy@example.test"},
		{Login: "bob", Password: "bob-pass", DisplayName: "Bob Wang", Email: "bob@example.test"},
		{Login: "gone", Password: "gone-pass", DisplayName: "Gone", Disabled: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Stop)
	for range 100 {
		if srv.Ready() {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	return "ldap://" + addr
}

type option func(*api.Deps)

func newEnv(t *testing.T, opts ...option) *env {
	pool := testdb.New(t)
	fakeHQ := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good-token-1234" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"name":"amy"}`))
	}))
	t.Cleanup(fakeHQ.Close)
	pub, priv, err := secret.GenerateKeys()
	if err != nil {
		t.Fatal(err)
	}
	sealer, _ := secret.NewSealer(pub)
	opener, _ := secret.NewOpener(priv)
	svc := &auth.Service{Pool: pool, LDAP: auth.LDAPConfig{URL: startLDAP(t), AllowPlaintext: true,
		BindDN: ldaptest.BindDN, BindPassword: ldaptest.BindPassword, BaseDN: ldaptest.BaseDN,
		UserFilter: "(&(objectClass=user)(sAMAccountName=%s))", LoginAttr: "sAMAccountName"}}
	logs := &syncBuffer{}
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	deps := api.Deps{Cfg: config.Config{Env: config.Dev}, Pool: pool, Auth: svc, Sealer: sealer, HQ: hq.New(fakeHQ.URL, 1, 0),
		Issues: &issue.Service{Pool: pool, Files: t.TempDir()}}
	var index *search.Service
	if url := os.Getenv("OHJ_TEST_OPENSEARCH_URL"); url != "" {
		name := fmt.Sprintf("ohj-test-%d", time.Now().UnixNano())
		location, _ := time.LoadLocation("Asia/Taipei")
		index = &search.Service{Pool: pool, URL: url, Index: name, Location: location}
		t.Cleanup(func() {
			req, _ := http.NewRequest("DELETE", url+"/"+name+"-*", nil)
			if res, err := http.DefaultClient.Do(req); err == nil {
				res.Body.Close()
			}
		})
		deps.Search = index
	}
	deps.Structures = &structure.Service{Pool: pool, Issues: deps.Issues, Search: index}
	deps.Agile = &agile.Service{Pool: pool, Issues: deps.Issues, Search: index}
	for _, o := range opts {
		o(&deps)
	}
	server := httptest.NewServer(api.New(deps))
	t.Cleanup(server.Close)
	if err := svc.CreateLocalAdmin(context.Background(), "rescue", adminPassword); err != nil {
		t.Fatal(err)
	}
	return &env{search: index, t: t, pool: pool, auth: svc, url: server.URL, opener: opener, logs: logs}
}

type client struct {
	e    *env
	http *http.Client
}

func (e *env) anon() *client {
	jar, _ := cookiejar.New(nil)
	return &client{e, &http.Client{Jar: jar}}
}

func (e *env) login(user, password string) *client {
	e.t.Helper()
	c := e.anon()
	c.must("POST", "/api/login", map[string]string{"username": user, "password": password}, nil)
	return c
}

func (e *env) admin() *client { return e.login("rescue", adminPassword) }

func (c *client) do(method, path string, body any) (int, string) {
	c.e.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.e.url+path, reader)
	if err != nil {
		c.e.t.Fatal(err)
	}
	req.Header.Set("X-OHJ", "1")
	res, err := c.http.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw)
}

// must 要求 2xx，並把回應解到 out。
func (c *client) must(method, path string, body, out any) {
	c.e.t.Helper()
	status, raw := c.do(method, path, body)
	if status < 200 || status > 299 {
		c.e.t.Fatalf("%s %s: %d %s", method, path, status, raw)
	}
	if out != nil {
		if err := json.Unmarshal([]byte(raw), out); err != nil {
			c.e.t.Fatalf("%s %s: 無法解析 %s: %v", method, path, raw, err)
		}
	}
}

// expect 要求特定狀態碼與錯誤代碼。
func (c *client) expect(status int, code, method, path string, body any) {
	c.e.t.Helper()
	got, raw := c.do(method, path, body)
	if got != status || (code != "" && !strings.Contains(raw, `"code":"`+code+`"`)) {
		c.e.t.Fatalf("%s %s: 期望 %d %s，實得 %d %s", method, path, status, code, got, raw)
	}
}

type idName struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Kind        string `json:"kind"`
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func issueService(e *env) *issue.Service { return &issue.Service{Pool: e.pool} }
