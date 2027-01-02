package api_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/linuxxunil/oh-my-jira/internal/jobs"
)

func TestLogin(t *testing.T) {
	e := newEnv(t)
	anon := e.anon()
	anon.expect(401, "unauthenticated", "GET", "/api/projects", nil)
	anon.expect(401, "invalid_credentials", "POST", "/api/login", map[string]string{"username": "amy", "password": "wrong"})
	anon.expect(401, "invalid_credentials", "POST", "/api/login", map[string]string{"username": "nobody", "password": "x"})
	anon.expect(403, "account_disabled", "POST", "/api/login", map[string]string{"username": "gone", "password": "gone-pass"})

	amy := e.login("AMY", "amy-pass")
	var me idName
	amy.must("GET", "/api/me", nil, &me)
	if me.Username != "amy" || me.DisplayName != "Amy Lin" || me.Kind != "ldap" {
		t.Fatalf("me = %+v", me)
	}
	var hasPassword bool
	if err := e.pool.QueryRow(context.Background(), `SELECT password_hash IS NOT NULL FROM users WHERE id=$1`, me.ID).Scan(&hasPassword); err != nil || hasPassword {
		t.Fatalf("不得保存網域密碼: %v %v", hasPassword, err)
	}

	admin := e.admin()
	admin.must("POST", fmt.Sprintf("/api/admin/users/%d/active", me.ID), map[string]bool{"active": false}, nil)
	amy.expect(401, "", "GET", "/api/me", nil)
	e.anon().expect(403, "account_disabled", "POST", "/api/login", map[string]string{"username": "amy", "password": "amy-pass"})

	var rescue idName
	admin.must("GET", "/api/me", nil, &rescue)
	admin.expect(409, "last_local_admin", "POST", fmt.Sprintf("/api/admin/users/%d/active", rescue.ID), map[string]bool{"active": false})

	admin.must("POST", "/api/logout", nil, nil)
	admin.expect(401, "", "GET", "/api/me", nil)
}

func TestDirectoryDown(t *testing.T) {
	e := newEnv(t)
	e.auth.LDAP.URL = "ldap://" + freeAddr(t)
	e.anon().expect(503, "directory_unavailable", "POST", "/api/login", map[string]string{"username": "amy", "password": "amy-pass"})
	e.admin()
}

func TestPlaintextLDAPRefused(t *testing.T) {
	e := newEnv(t)
	e.auth.LDAP.AllowPlaintext = false
	e.anon().expect(503, "directory_unavailable", "POST", "/api/login", map[string]string{"username": "amy", "password": "amy-pass"})
}

func TestLockout(t *testing.T) {
	e := newEnv(t)
	anon := e.anon()
	for range 5 {
		anon.expect(401, "invalid_credentials", "POST", "/api/login", map[string]string{"username": "bob", "password": "no"})
	}
	anon.expect(429, "account_locked", "POST", "/api/login", map[string]string{"username": "bob", "password": "bob-pass"})
}

func TestPermissions(t *testing.T) {
	e := newEnv(t)
	admin, amy := e.admin(), e.login("amy", "amy-pass")
	var me idName
	amy.must("GET", "/api/me", nil, &me)
	admin.must("POST", "/api/projects", map[string]any{"key": "DEMO", "name": "Demo"}, nil)

	// 新專案在設定成員前只有管理員看得到
	var list []struct{ Key string }
	amy.must("GET", "/api/projects", nil, &list)
	if len(list) != 0 {
		t.Fatalf("尚未設定成員就看得到: %v", list)
	}
	amy.expect(404, "not_found", "GET", "/api/projects/DEMO", nil)
	amy.expect(404, "not_found", "GET", "/api/projects/DEMO/actors", nil)
	amy.expect(403, "forbidden", "POST", "/api/projects", map[string]any{"key": "XX", "name": "x"})

	var group struct{ ID int64 }
	admin.must("POST", "/api/admin/groups", map[string]string{"name": "dev"}, &group)
	admin.must("POST", fmt.Sprintf("/api/admin/groups/%d/members/%d", group.ID, me.ID), nil, nil)
	var roles []struct {
		ID   int64
		Name string
	}
	admin.must("GET", "/api/roles", nil, &roles)
	viewer := roles[2].ID
	admin.must("POST", "/api/projects/DEMO/actors", map[string]any{"roleId": viewer, "groupId": group.ID}, nil)

	var p struct{ Permissions []string }
	amy.must("GET", "/api/projects/DEMO", nil, &p)
	if len(p.Permissions) != 1 || p.Permissions[0] != "browse" {
		t.Fatalf("permissions = %v", p.Permissions)
	}
	amy.expect(403, "forbidden", "POST", "/api/projects/DEMO/actors", map[string]any{"roleId": viewer, "userId": me.ID})

	// 移出群組立即生效
	admin.must("DELETE", fmt.Sprintf("/api/admin/groups/%d/members/%d", group.ID, me.ID), nil, nil)
	amy.expect(404, "not_found", "GET", "/api/projects/DEMO", nil)
}

func TestPlaceholderAndMapping(t *testing.T) {
	e := newEnv(t)
	admin := e.admin()
	// 同名佔位帳號：首次登入直接啟用
	var amyPlaceholder idName
	admin.must("POST", "/api/admin/users/placeholder", map[string]string{"hqUsername": "amy", "displayName": "Amy (HQ)"}, &amyPlaceholder)
	amy := e.login("amy", "amy-pass")
	var me idName
	amy.must("GET", "/api/me", nil, &me)
	if me.ID != amyPlaceholder.ID || me.Kind != "ldap" {
		t.Fatalf("應沿用佔位帳號: %+v %+v", me, amyPlaceholder)
	}

	// 名稱不同：管理員手動對應，登入身分併入佔位帳號
	var bobPlaceholder idName
	admin.must("POST", "/api/admin/users/placeholder", map[string]string{"hqUsername": "b.wang", "displayName": "Bob (HQ)"}, &bobPlaceholder)
	bob := e.login("bob", "bob-pass")
	var bobUser idName
	bob.must("GET", "/api/me", nil, &bobUser)
	admin.must("POST", "/api/projects", map[string]any{"key": "DEMO", "name": "Demo"}, nil)
	admin.must("POST", "/api/projects/DEMO/actors", map[string]any{"roleId": 2, "userId": bobUser.ID}, nil)
	admin.expect(409, "mapping_conflict", "POST", fmt.Sprintf("/api/admin/users/%d/hq-mapping", bobUser.ID), map[string]string{"hqUsername": "amy"})
	var kept struct{ ID int64 }
	admin.must("POST", fmt.Sprintf("/api/admin/users/%d/hq-mapping", bobUser.ID), map[string]string{"hqUsername": "B.Wang"}, &kept)
	if kept.ID != bobPlaceholder.ID {
		t.Fatalf("kept = %d", kept.ID)
	}
	bob.expect(401, "", "GET", "/api/me", nil)
	bob = e.login("bob", "bob-pass")
	bob.must("GET", "/api/me", nil, &bobUser)
	if bobUser.ID != bobPlaceholder.ID {
		t.Fatalf("登入後應是佔位帳號: %+v", bobUser)
	}
	bob.must("GET", "/api/projects/DEMO", nil, nil)
}

type fakeMail struct{ to []string }

func (f *fakeMail) Send(to, _, _ string) error { f.to = append(f.to, to); return nil }

func TestHQToken(t *testing.T) {
	e := newEnv(t)
	amy := e.login("amy", "amy-pass")
	soon := time.Now().AddDate(0, 0, 10).Format(time.DateOnly)
	amy.expect(400, "token_rejected", "PUT", "/api/me/hq-token", map[string]string{"token": "bad-token-9999", "expiresAt": soon})
	_, saved := amy.do("PUT", "/api/me/hq-token", map[string]string{"token": "good-token-1234", "expiresAt": soon})
	_, read := amy.do("GET", "/api/me/hq-token", nil)
	for name, text := range map[string]string{"儲存回應": saved, "讀取回應": read, "日誌": e.logs.String()} {
		if strings.Contains(text, "good-token") {
			t.Fatalf("%s 含明文權杖: %s", name, text)
		}
	}
	if !strings.Contains(read, `"masked":"••••1234"`) || !strings.Contains(read, `"status":"valid"`) {
		t.Fatalf("read = %s", read)
	}

	var me idName
	amy.must("GET", "/api/me", nil, &me)
	mail := &fakeMail{}
	tokens := &jobs.Tokens{Pool: e.pool, Opener: e.opener, Mail: mail, OpsEmail: "ops@example.test"}
	got, err := tokens.Decrypt(context.Background(), me.ID, "test")
	if err != nil || got != "good-token-1234" {
		t.Fatalf("decrypt = %q %v", got, err)
	}
	var logged int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM hq_token_access_log WHERE user_id=$1 AND purpose='test'`, me.ID).Scan(&logged); err != nil || logged != 1 {
		t.Fatalf("稽核紀錄 = %d %v", logged, err)
	}
	for range 2 {
		if err := tokens.Remind(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Join(mail.to, ",") != "amy@example.test,ops@example.test" {
		t.Fatalf("提醒只寄一次給本人與維運: %v", mail.to)
	}
	mail.to = nil
	tokens.ServiceExpires = time.Now().AddDate(0, 0, 3).Format(time.DateOnly)
	for range 2 {
		if err := tokens.Remind(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Join(mail.to, ",") != "ops@example.test" {
		t.Fatalf("服務權杖提醒應只寄一次給維運: %v", mail.to)
	}
}
