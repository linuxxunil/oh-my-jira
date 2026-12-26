package api_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"github.com/linuxxunil/oh-my-jira/internal/notify"
)

type issueJSON struct {
	ID                int64          `json:"id"`
	Key               string         `json:"key"`
	Summary           string         `json:"summary"`
	Description       string         `json:"description"`
	Labels            []string       `json:"labels"`
	Duedate           *string        `json:"duedate"`
	AssigneeID        *int64         `json:"assigneeId"`
	Version           int64          `json:"version"`
	Voided            bool           `json:"voided"`
	TimeSpent         int            `json:"timeSpent"`
	RemainingEstimate *int           `json:"remainingEstimate"`
	Custom            map[string]any `json:"custom"`
}

type issueView struct {
	Issue  issueJSON `json:"issue"`
	Extras struct {
		Comments    []struct{ ID int64 }          `json:"comments"`
		Attachments []struct{ ID int64 }          `json:"attachments"`
		Worklogs    []struct{ ID int64 }          `json:"worklogs"`
		Links       []struct{ Label, Key string } `json:"links"`
		Watching    bool                          `json:"watching"`
		Votes       int                           `json:"votes"`
	} `json:"extras"`
	Children []struct{ Key, Relation string } `json:"children"`
}

// project 建立專案 ABC，amy、bob 是成員；回傳類型名稱到 ID。
func project(e *env) (*client, *client, map[string]int64, map[string]int64) {
	e.t.Helper()
	admin := e.admin()
	admin.must("POST", "/api/projects", map[string]any{"key": "ABC", "name": "Abc"}, nil)
	amy, bob := e.login("amy", "amy-pass"), e.login("bob", "bob-pass")
	var users []idName
	admin.must("GET", "/api/users", nil, &users)
	ids := map[string]int64{}
	for _, u := range users {
		ids[u.Username] = u.ID
	}
	var roles []struct {
		ID   int64
		Name string
	}
	admin.must("GET", "/api/roles", nil, &roles)
	for _, name := range []string{"amy", "bob"} {
		admin.must("POST", "/api/projects/ABC/actors", map[string]any{"roleId": 2, "userId": ids[name]}, nil)
	}
	types := map[string]int64{}
	var raw struct {
		Types []struct {
			ID   int64
			Name string
		}
	}
	admin.must("GET", "/api/projects/ABC/config", nil, &raw)
	for _, t := range raw.Types {
		types[t.Name] = t.ID
	}
	return amy, bob, types, ids
}

func (c *client) create(typeID int64, fields map[string]any) issueJSON {
	c.e.t.Helper()
	var out issueJSON
	c.must("POST", "/api/issues", map[string]any{"projectKey": "ABC", "typeId": typeID, "fields": fields}, &out)
	return out
}

func (c *client) view(key string) issueView {
	c.e.t.Helper()
	var v issueView
	c.must("GET", "/api/issues/"+key, nil, &v)
	return v
}

func (c *client) upload(path, name string, content []byte) int {
	c.e.t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, _ := w.CreateFormFile("file", name)
	part.Write(content)
	w.Close()
	req, _ := http.NewRequest("POST", c.e.url+path, &body)
	req.Header.Set("X-OHJ", "1")
	req.Header.Set("Content-Type", w.FormDataContentType())
	res, err := c.http.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func TestIssueFieldsAndScreens(t *testing.T) {
	e := newEnv(t)
	amy, _, types, _ := project(e)
	admin := e.admin()
	var field struct{ ID int64 }
	admin.must("POST", "/api/admin/custom-fields", map[string]any{"name": "嚴重度", "type": "select",
		"options": []map[string]any{{"value": "高"}, {"value": "低"}}}, &field)
	var plugin struct{ ID int64 }
	admin.must("POST", "/api/admin/custom-fields", map[string]any{"name": "外掛", "type": "unsupported"}, &plugin)
	cf := "cf_" + itoa(field.ID)
	admin.must("PUT", "/api/projects/ABC/screens", map[string]any{"kind": "create", "typeId": types["Bug"],
		"fields": []map[string]any{{"field": "summary", "required": true}, {"field": cf, "required": true}}}, nil)
	amy.expect(400, "required", "POST", "/api/issues", map[string]any{"projectKey": "ABC", "typeId": types["Bug"], "fields": map[string]any{"summary": "x"}})
	amy.expect(400, "invalid_value", "POST", "/api/issues", map[string]any{"projectKey": "ABC", "typeId": types["Bug"], "fields": map[string]any{"summary": "x", cf: "中"}})
	i := amy.create(types["Bug"], map[string]any{"summary": "x", cf: "高"})
	if i.Custom[itoa(field.ID)] != "高" {
		t.Fatalf("自訂欄位：%v", i.Custom)
	}
	amy.expect(400, "required", "PATCH", "/api/issues/"+i.Key, map[string]any{"changes": map[string]any{"summary": " "}})
	// 不支援的欄位：保留原值且唯讀
	if _, err := e.pool.Exec(context.Background(), `UPDATE issues SET custom = custom || jsonb_build_object($2::text, '{"x":1}'::jsonb) WHERE id=$1`, i.ID, itoa(plugin.ID)); err != nil {
		t.Fatal(err)
	}
	amy.expect(400, "field_read_only", "PATCH", "/api/issues/"+i.Key, map[string]any{"changes": map[string]any{"cf_" + itoa(plugin.ID): "y"}})
	amy.must("PATCH", "/api/issues/"+i.Key, map[string]any{"changes": map[string]any{"summary": "y"}}, nil)
	if amy.view(i.Key).Issue.Custom[itoa(plugin.ID)] == nil {
		t.Fatal("不支援的欄位值遺失")
	}
}

func TestIssueEditing(t *testing.T) {
	e := newEnv(t)
	amy, bob, types, ids := project(e)
	desc := "||a||b||\r\n|1|2|\n{code}\n<b>\n{code}\n[~bob]  \n"
	i := amy.create(types["Task"], map[string]any{"summary": "第一張", "description": desc, "labels": []string{"b", "a"}, "duedate": "2027-01-02", "originalEstimate": 3600})
	if i.Key != "ABC-L1" || i.Description != desc || strings.Join(i.Labels, ",") != "a,b" || *i.Duedate != "2027-01-02" || *i.RemainingEstimate != 3600 {
		t.Fatalf("建立結果：%+v", i)
	}
	sub := amy.create(types["Sub-task"], map[string]any{"summary": "子", "parentId": i.ID})
	if v := amy.view(i.Key); len(v.Children) != 1 || v.Children[0].Key != sub.Key || v.Children[0].Relation != "subtask" {
		t.Fatalf("子任務：%+v", v.Children)
	}
	amy.expect(400, "required", "POST", "/api/issues", map[string]any{"projectKey": "ABC", "typeId": types["Sub-task"], "fields": map[string]any{"summary": "無父"}})
	amy.expect(400, "invalid_parent", "PATCH", "/api/issues/"+i.Key, map[string]any{"changes": map[string]any{"epicId": sub.ID}})

	// 同一欄位被他人先改 → 衝突；不同欄位 → 都保留
	bob.must("PATCH", "/api/issues/"+i.Key, map[string]any{"changes": map[string]any{"summary": "Bob 改"}, "original": map[string]any{"summary": "第一張"}}, nil)
	amy.expect(409, "edit_conflict", "PATCH", "/api/issues/"+i.Key, map[string]any{"changes": map[string]any{"summary": "Amy 改"}, "original": map[string]any{"summary": "第一張"}})
	amy.must("PATCH", "/api/issues/"+i.Key, map[string]any{"changes": map[string]any{"assigneeId": ids["bob"]}, "original": map[string]any{"assigneeId": nil}}, nil)
	if got := amy.view(i.Key).Issue; got.Summary != "Bob 改" || *got.AssigneeID != ids["bob"] {
		t.Fatalf("合併後：%+v", got)
	}
	var history []struct {
		Source string
		Items  []struct{ Field, FromText, ToText string }
	}
	amy.must("GET", "/api/issues/"+i.Key+"/history", nil, &history)
	last := history[len(history)-1]
	if last.Source != "user" || last.Items[0].Field != "assigneeId" || last.Items[0].ToText != "Bob Wang" {
		t.Fatalf("歷史：%+v", last)
	}

	// 換成總部 key 後舊編號仍可開啟
	tx, err := e.pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	svc := issueService(e)
	if err := svc.Rekey(context.Background(), tx, i.ID, "ABC-501"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	if v := amy.view(i.Key); v.Issue.Key != "ABC-501" {
		t.Fatalf("別名：%+v", v.Issue)
	}
	// 已有總部 key 者不能作廢
	amy.expect(409, "already_in_hq", "POST", "/api/issues/ABC-501/void", map[string]any{"voided": true})
}

func TestCollaboration(t *testing.T) {
	e := newEnv(t)
	amy, bob, types, _ := project(e)
	a := amy.create(types["Task"], map[string]any{"summary": "甲", "originalEstimate": 36000})
	b := amy.create(types["Task"], map[string]any{"summary": "乙"})
	path := "/api/issues/" + a.Key

	amy.must("POST", path+"/comments", map[string]any{"body": "請看 [~bob]"}, nil)
	bob.must("POST", path+"/comments", map[string]any{"body": "bob 的留言"}, nil)
	amy.expect(400, "empty_content", "POST", path+"/comments", map[string]any{"body": " "})
	amy.must("POST", path+"/worklogs", map[string]any{"timeSpent": "1h 30m"}, nil)
	amy.expect(400, "invalid_duration", "POST", path+"/worklogs", map[string]any{"timeSpent": "abc"})
	amy.must("POST", path+"/links", map[string]any{"typeId": 1, "targetKey": b.Key, "outward": true}, nil)
	amy.expect(409, "duplicate", "POST", path+"/links", map[string]any{"typeId": 1, "targetKey": b.Key, "outward": true})
	amy.expect(400, "invalid_value", "POST", path+"/remote-links", map[string]any{"url": "javascript:alert(1)"})
	amy.must("POST", path+"/remote-links", map[string]any{"url": "https://example.test/x", "title": "x"}, nil)
	bob.must("PUT", path+"/watch", nil, nil)
	bob.must("PUT", path+"/vote", nil, nil)
	amy.expect(409, "cannot_vote_own", "PUT", path+"/vote", nil)
	if status := amy.upload(path+"/attachments", "../../evil.html", []byte("<script>alert(1)</script>")); status != 201 {
		t.Fatal("上傳", status)
	}

	v := bob.view(a.Key)
	x := v.Extras
	if len(x.Comments) != 2 || len(x.Worklogs) != 1 || len(x.Attachments) != 1 || !x.Watching || x.Votes != 1 ||
		len(x.Links) != 1 || x.Links[0].Label != "blocks" || v.Issue.TimeSpent != 5400 || *v.Issue.RemainingEstimate != 30600 {
		t.Fatalf("附屬內容：%+v %+v", x, v.Issue)
	}
	if other := amy.view(b.Key).Extras.Links; len(other) != 1 || other[0].Label != "is blocked by" {
		t.Fatalf("反向連結：%+v", other)
	}
	// 附件一律下載，不以 HTML 執行
	req, _ := http.NewRequest("GET", e.url+"/api/attachments/"+itoa(x.Attachments[0].ID), nil)
	res, err := bob.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.Header.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment; filename=evil.html") || len(body) == 0 {
		t.Fatalf("附件回應：%v %d", res.Header, len(body))
	}
	if status, _ := e.anon().do("GET", "/api/attachments/"+itoa(x.Attachments[0].ID), nil); status != 401 {
		t.Fatal("未登入可下載附件", status)
	}

	bob.must("PUT", path+"/comments/"+itoa(x.Comments[1].ID), map[string]any{"body": "改過"}, nil)
	amy.expect(403, "forbidden", "PUT", path+"/comments/"+itoa(x.Comments[1].ID), map[string]any{"body": "別人改"})
	amy.must("DELETE", path+"/attachments/"+itoa(x.Attachments[0].ID), nil, nil)
	var links struct {
		Extras struct {
			Links       []struct{ ID int64 }
			RemoteLinks []struct{ ID int64 }
		}
	}
	amy.must("GET", path, nil, &links)
	amy.must("DELETE", path+"/links/"+itoa(links.Extras.Links[0].ID), nil, nil)
	amy.must("DELETE", path+"/remote-links/"+itoa(links.Extras.RemoteLinks[0].ID), nil, nil)

	// 刪除：成員只能刪自己的
	amy.expect(403, "forbidden", "DELETE", path+"/comments/"+itoa(x.Comments[1].ID), nil)
	amy.must("DELETE", path+"/comments/"+itoa(x.Comments[0].ID), nil, nil)
	amy.must("DELETE", path+"/worklogs/"+itoa(x.Worklogs[0].ID), nil, nil)
	if got := amy.view(a.Key); len(got.Extras.Comments) != 1 || got.Issue.TimeSpent != 0 {
		t.Fatalf("刪除後：%+v", got)
	}
	var history []struct {
		Items []struct{ Field, FromText string }
	}
	amy.must("GET", path+"/history", nil, &history)
	found := false
	for _, h := range history {
		for _, it := range h.Items {
			found = found || (it.Field == "comment" && it.FromText == "請看 [~bob]")
		}
	}
	if !found {
		t.Fatal("歷史沒有刪除紀錄")
	}

	var rendered []string
	amy.must("POST", "/api/render", map[string]any{"texts": []string{"[~bob] <i>"}, "issueKey": a.Key}, &rendered)
	if rendered[0] != `<p><span class="mention">@Bob Wang</span> &lt;i&gt;</p>` {
		t.Fatal(rendered[0])
	}
}

func TestIssueNeverDeleted(t *testing.T) {
	e := newEnv(t)
	amy, _, types, _ := project(e)
	i := amy.create(types["Task"], map[string]any{"summary": "誤建"})
	e.admin().expect(405, "issue_not_deletable", "DELETE", "/api/issues/"+i.Key, nil)
	for _, sql := range []string{"DELETE FROM issues", "TRUNCATE issues CASCADE"} {
		if _, err := e.pool.Exec(context.Background(), sql); err == nil {
			t.Fatal("資料庫層允許", sql)
		}
	}
	amy.must("POST", "/api/issues/"+i.Key+"/void", map[string]any{"voided": true}, nil)
	if !amy.view(i.Key).Issue.Voided {
		t.Fatal("作廢後應仍可查閱且標示")
	}
	// 沒有專案權限的人看不到
	admin := e.admin()
	admin.must("POST", "/api/projects", map[string]any{"key": "SEC", "name": "s"}, nil)
	var secret issueJSON
	var cfg struct{ Types []struct{ ID int64 } }
	admin.must("GET", "/api/projects/SEC/config", nil, &cfg)
	admin.must("POST", "/api/issues", map[string]any{"projectKey": "SEC", "typeId": cfg.Types[2].ID, "fields": map[string]any{"summary": "秘"}}, &secret)
	amy.expect(404, "not_found", "GET", "/api/issues/"+secret.Key, nil)
	amy.expect(404, "not_found", "POST", "/api/issues/"+i.Key+"/links", map[string]any{"typeId": 1, "targetKey": secret.Key, "outward": true})
}

type fakeSender struct {
	fail bool
	sent []string
}

func (f *fakeSender) Send(to, subject, body string) error {
	if f.fail {
		return errors.New("smtp down")
	}
	f.sent = append(f.sent, to+" "+subject)
	return nil
}

func TestNotifications(t *testing.T) {
	e := newEnv(t)
	amy, bob, types, ids := project(e)
	i := amy.create(types["Task"], map[string]any{"summary": "通知", "assigneeId": ids["bob"]})
	var box struct {
		Unread int
		Items  []struct{ Event, Key string }
	}
	bob.must("GET", "/api/notifications", nil, &box)
	if box.Unread != 1 || box.Items[0].Event != "assigned" {
		t.Fatalf("站內通知：%+v", box)
	}
	amy.must("GET", "/api/notifications", nil, &box)
	if box.Unread != 0 {
		t.Fatal("自己的操作不該通知自己")
	}
	// SMTP 故障：保留待寄並延後重試
	sender := &fakeSender{fail: true}
	ctx := context.Background()
	if err := notify.SendDue(ctx, e.pool, sender, "http://ohj.test"); err != nil {
		t.Fatal(err)
	}
	var attempts int
	var later bool
	if err := e.pool.QueryRow(ctx, `SELECT email_attempts, email_due > now() FROM notifications`).Scan(&attempts, &later); err != nil || attempts != 1 || !later {
		t.Fatal(attempts, later, err)
	}
	sender.fail = false
	if _, err := e.pool.Exec(ctx, `UPDATE notifications SET email_due = now()`); err != nil {
		t.Fatal(err)
	}
	if err := notify.SendDue(ctx, e.pool, sender, "http://ohj.test"); err != nil {
		t.Fatal(err)
	}
	if len(sender.sent) != 1 || sender.sent[0] != "bob@example.test [ABC-L1] Amy Lin 指派給你: 通知" {
		t.Fatalf("%q", sender.sent)
	}
	// 偏好：關閉留言通知
	bob.must("PUT", "/api/me/notify-prefs", []map[string]any{{"event": "commented", "email": false, "inApp": false}}, nil)
	amy.must("POST", "/api/issues/"+i.Key+"/comments", map[string]any{"body": "hi"}, nil)
	bob.must("GET", "/api/notifications", nil, &box)
	if len(box.Items) != 1 {
		t.Fatalf("偏好未生效：%+v", box)
	}
	// 匯入與同步不通知
	if _, err := e.pool.Exec(ctx, `DELETE FROM notifications`); err != nil {
		t.Fatal(err)
	}
	tx, _ := e.pool.Begin(ctx)
	if err := notify.Emit(ctx, tx, 0, "import", i.ID, notify.Event{Kind: "updated"}); err != nil {
		t.Fatal(err)
	}
	tx.Commit(ctx)
	var n int
	e.pool.QueryRow(ctx, `SELECT count(*) FROM notifications`).Scan(&n)
	if n != 0 {
		t.Fatal("匯入產生通知")
	}
}

func TestProjectSettings(t *testing.T) {
	e := newEnv(t)
	amy, _, types, ids := project(e)
	admin := e.admin()
	admin.must("PUT", "/api/projects/ABC", map[string]any{"name": "改名", "leadId": ids["amy"]}, nil)
	var component, version struct{ ID int64 }
	amy.expect(403, "forbidden", "POST", "/api/projects/ABC/components", map[string]any{"name": "UI"})
	admin.must("POST", "/api/projects/ABC/components", map[string]any{"name": "UI"}, &component)
	admin.must("PUT", "/api/projects/ABC/components/"+itoa(component.ID), map[string]any{"name": "介面"}, nil)
	admin.must("POST", "/api/projects/ABC/versions", map[string]any{"name": "1.0", "releaseDate": "2027-03-01"}, &version)
	admin.must("PUT", "/api/projects/ABC/versions/"+itoa(version.ID), map[string]any{"name": "1.0", "released": true}, nil)
	i := amy.create(types["Bug"], map[string]any{"summary": "s", "componentIds": []int64{component.ID}, "fixVersionIds": []int64{version.ID}})
	amy.expect(400, "invalid_value", "PATCH", "/api/issues/"+i.Key, map[string]any{"changes": map[string]any{"componentIds": []int64{999}}})
	var history []struct {
		Items []struct{ Field, ToText string }
	}
	amy.must("PATCH", "/api/issues/"+i.Key, map[string]any{"changes": map[string]any{"componentIds": []int64{}}}, nil)
	amy.must("GET", "/api/issues/"+i.Key+"/history", nil, &history)
	if len(history) != 2 || history[1].Items[0].Field != "componentIds" {
		t.Fatalf("歷史：%+v", history)
	}
}
