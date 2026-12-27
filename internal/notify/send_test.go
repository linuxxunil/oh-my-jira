package notify_test

import (
	"bufio"
	"context"
	"mime"
	"net"
	"strings"
	"sync"
	"testing"

	"github.com/linuxxunil/oh-my-jira/internal/mail"
	"github.com/linuxxunil/oh-my-jira/internal/notify"
	"github.com/linuxxunil/oh-my-jira/internal/testdb"
)

// testSMTP 是最小的測試用 SMTP 伺服器；fail 時拒收收件人。
type testSMTP struct {
	mu   sync.Mutex
	fail bool
	data []string
}

func (s *testSMTP) start(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return l.Addr().String()
}

func (s *testSMTP) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	reply := func(v string) { c.Write([]byte(v + "\r\n")) }
	reply("220 test")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		s.mu.Lock()
		fail := s.fail
		s.mu.Unlock()
		switch verb := strings.ToUpper(line[:min(4, len(line))]); {
		case verb == "RCPT" && fail:
			reply("451 try later")
		case verb == "DATA":
			reply("354 go")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil || l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			s.mu.Lock()
			s.data = append(s.data, b.String())
			s.mu.Unlock()
			reply("250 ok")
		case verb == "QUIT":
			reply("221 bye")
			return
		default:
			reply("250 ok")
		}
	}
}

func TestSendRetriesAndLocales(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users (id, username, display_name, email, kind, locale, is_admin) VALUES
		(101,'zh','中文','zh@example.test','ldap','zh-TW',true), (102,'en','English','en@example.test','ldap','en',true)`)
	exec(`INSERT INTO projects (id, key, name) VALUES (101,'MAIL','m')`)
	exec(`INSERT INTO issue_types (id, project_id, name, kind) VALUES (101,101,'Task','standard')`)
	exec(`INSERT INTO issues (id, project_id, type_id, key, summary, status_id) VALUES (101,101,101,'MAIL-1','主旨',1)`)
	exec(`INSERT INTO notifications (user_id, issue_id, event, email_due) VALUES (101,101,'commented',now()), (102,101,'commented',now())`)

	server := &testSMTP{fail: true}
	sender := mail.SMTP{Addr: server.start(t), From: "ohj@example.test", AllowPlaintext: true}
	if err := notify.SendDue(ctx, pool, sender, "http://ohj.test"); err != nil {
		t.Fatal(err)
	}
	var waiting int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE email_attempts=1 AND email_due > now()`).Scan(&waiting); err != nil || waiting != 2 {
		t.Fatal("應保留兩封待重試", waiting, err)
	}
	server.mu.Lock()
	server.fail = false
	server.mu.Unlock()
	exec(`UPDATE notifications SET email_due = now()`)
	if err := notify.SendDue(ctx, pool, sender, "http://ohj.test"); err != nil {
		t.Fatal(err)
	}
	server.mu.Lock()
	defer server.mu.Unlock()
	subjects := ""
	for _, m := range server.data {
		for _, line := range strings.Split(m, "\r\n") {
			if v, ok := strings.CutPrefix(line, "Subject: "); ok {
				s, err := new(mime.WordDecoder).DecodeHeader(v)
				if err != nil {
					t.Fatal(err)
				}
				subjects += s + "\n"
			}
		}
	}
	for _, want := range []string{"[MAIL-1] 新增了留言: 主旨", "[MAIL-1] commented: 主旨"} {
		if !strings.Contains(subjects, want) {
			t.Fatalf("缺少 %q：%q", want, subjects)
		}
	}
}
