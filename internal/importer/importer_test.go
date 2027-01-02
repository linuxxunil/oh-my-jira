package importer_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/linuxxunil/oh-my-jira/internal/hq"
	"github.com/linuxxunil/oh-my-jira/internal/hq/hqtest"
	"github.com/linuxxunil/oh-my-jira/internal/importer"
	"github.com/linuxxunil/oh-my-jira/internal/testdb"
)

type M = hqtest.M

const when = "2026-03-01T10:00:00.000+0800"

var (
	amy = M{"name": "amy", "displayName": "Amy"}
	bob = M{"name": "bob", "displayName": "Bob"}
)

func status(id, name, category string) M {
	return M{"id": id, "name": name, "statusCategory": M{"key": category}}
}

func newIssue(id, key, typeName, summary string, extra M) *hqtest.Issue {
	project, _, _ := strings.Cut(key, "-")
	fields := M{"summary": summary, "project": M{"id": "1" + project, "key": project},
		"issuetype": M{"id": "t" + typeName, "name": typeName, "subtask": typeName == "Sub-task"},
		"status":    status("10", "Open", "new"), "reporter": amy, "creator": amy, "created": when, "updated": when}
	for k, v := range extra {
		fields[k] = v
	}
	return &hqtest.Issue{ID: id, Key: key, Fields: fields}
}

func comment(id, body string, visibility any) M {
	c := M{"id": id, "author": bob, "body": body, "created": when, "updated": when}
	if visibility != nil {
		c["visibility"] = visibility
	}
	return c
}

func fixture(t *testing.T) *hqtest.Server {
	s := hqtest.New()
	t.Cleanup(s.Close)
	s.Projects["ABC"] = M{"id": "1ABC", "key": "ABC", "name": "Abc 專案", "lead": amy,
		"issueTypes": []M{{"id": "tEpic", "name": "Epic"}, {"id": "tStory", "name": "Story"}, {"id": "tSub-task", "name": "Sub-task", "subtask": true}},
		"components": []M{{"id": "c1", "name": "後端"}}, "versions": []M{{"id": "v1", "name": "1.0", "released": true, "releaseDate": "2026-02-01"}}}
	s.Statuses = []M{status("10", "Open", "new"), status("20", "In Review", "indeterminate"), status("30", "Closed", "done")}
	s.Priorities = []M{{"id": "1", "name": "High"}}
	s.Resolutions = []M{{"id": "1", "name": "Done"}}
	s.LinkTypes = []M{{"id": "l1", "name": "Blocks", "inward": "is blocked by", "outward": "blocks"}}
	s.Fields = []M{
		{"id": "customfield_1", "name": "Epic Link", "custom": true, "schema": M{"custom": "com.pyxis.greenhopper.jira:gh-epic-link"}},
		{"id": "customfield_2", "name": "客戶", "custom": true, "schema": M{"custom": "com.x:select"}},
		{"id": "customfield_3", "name": "外掛欄位", "custom": true, "schema": M{"custom": "com.vendor:magic"}},
	}
	s.Issues["ABC-1"] = newIssue("101", "ABC-1", "Epic", "史詩", nil)
	story := newIssue("102", "ABC-2", "Story", "故事", M{
		"description": "h1. 原文 {code}x{code}", "status": status("20", "In Review", "indeterminate"), "assignee": bob,
		"priority": M{"id": "1", "name": "High"}, "labels": []string{"api"}, "components": []M{{"id": "c1", "name": "後端"}},
		"fixVersions": []M{{"id": "v1", "name": "1.0"}}, "timeestimate": 3600, "timespent": 1800,
		"customfield_1": "ABC-1", "customfield_2": M{"value": "甲公司"}, "customfield_3": M{"odd": 1},
		"issuelinks": []M{{"id": "900", "type": M{"id": "l1", "name": "Blocks", "inward": "is blocked by", "outward": "blocks"},
			"outwardIssue": M{"key": "OUT-7"}}},
	})
	story.Fields["attachment"] = []M{{"id": "500", "filename": "規格.txt", "author": amy, "created": when, "size": 6,
		"content": s.URL + "/secure/attachment/500"}}
	s.Files["500"] = "內容"
	// 超過內嵌上限，需分頁讀取
	story.Comments = []M{comment("c1", "一", nil), comment("c2", "二", nil), comment("c3", "三", nil),
		comment("c4", "機密留言", M{"type": "role", "value": "Developers"})}
	story.Worklogs = []M{{"id": "w1", "author": bob, "comment": "做", "started": when, "timeSpentSeconds": 1800}}
	story.RemoteLinks = []M{{"id": 7, "object": M{"url": "https://example.test/x", "title": "文件"}}}
	story.Histories = []M{{"id": "h1", "author": bob, "created": when,
		"items": []M{{"field": "status", "fromString": "Open", "toString": "In Review"}}}}
	s.Issues["ABC-2"] = story
	s.Issues["ABC-3"] = newIssue("103", "ABC-3", "Sub-task", "子工作", M{"parent": M{"key": "ABC-2"}})
	s.Issues["ABC-4"] = newIssue("104", "ABC-4", "Story", "受限議題", M{"security": M{"name": "內部"}})
	outside := newIssue("207", "OUT-7", "Story", "範圍外", nil)
	outside.OutOfScope = true
	s.Issues["OUT-7"] = outside
	return s
}

type env struct {
	t     *testing.T
	pool  *pgxpool.Pool
	hq    *hqtest.Server
	s     *importer.Service
	admin int64
}

func setup(t *testing.T) *env {
	pool := testdb.New(t)
	fake := fixture(t)
	client := hq.New(fake.URL, 1, 0)
	client.Backoff, client.MaxRetries = time.Millisecond, 1
	e := &env{t: t, pool: pool, hq: fake, s: &importer.Service{Pool: pool, HQ: client, Token: hqtest.Token, Files: t.TempDir()}}
	if err := pool.QueryRow(context.Background(), `INSERT INTO users (username, display_name, kind, is_admin) VALUES ('rescue','R','local',true) RETURNING id`).Scan(&e.admin); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *env) run(mode string) importer.Run {
	e.t.Helper()
	ctx := context.Background()
	id, err := e.s.Request(ctx, e.admin, mode, []string{"ABC"}, "")
	if err != nil {
		e.t.Fatal(err)
	}
	if err := e.s.RunPending(ctx); err != nil {
		e.t.Fatal(err)
	}
	runs, err := e.s.Runs(ctx)
	if err != nil || runs[0].ID != id {
		e.t.Fatal(runs, err)
	}
	return runs[0]
}

// query 回傳單一值的文字。
func (e *env) query(sql string) string {
	e.t.Helper()
	var out string
	if err := e.pool.QueryRow(context.Background(), `SELECT coalesce((`+sql+`)::text,'')`).Scan(&out); err != nil {
		e.t.Fatal(sql, err)
	}
	return out
}

func (e *env) expect(sql, want string) {
	e.t.Helper()
	if got := e.query(sql); got != want {
		e.t.Errorf("%s\n  得 %q，期望 %q", sql, got, want)
	}
}

func (e *env) total() string {
	tables := []string{"issues", "comments", "attachments", "worklogs", "issue_links", "remote_links", "changes", "users", "statuses", "issue_types", "custom_fields"}
	out := []string{}
	for _, t := range tables {
		out = append(out, t+"="+e.query(`SELECT count(*) FROM `+t))
	}
	return strings.Join(out, " ")
}

func TestImport(t *testing.T) {
	e := setup(t)
	run := e.run("import")
	if run.Status != "done" {
		t.Fatal(run.Status, run.Error)
	}
	if got := run.Summary.Counts["issue"]; got.OK != 3 || got.Skipped != 1 || got.Failed != 0 {
		items, _ := e.s.Items(context.Background(), run.ID)
		t.Fatalf("issue %+v %+v", got, items)
	}
	for _, r := range e.hq.Requests {
		if !strings.HasPrefix(r, "GET ") {
			t.Fatal("匯入發出寫入請求", r)
		}
	}
	// 沿用總部 key，欄位與關係完整
	e.expect(`SELECT summary||'|'||description FROM issues WHERE key='ABC-2'`, "故事|h1. 原文 {code}x{code}")
	e.expect(`SELECT s.name||'|'||s.category FROM issues i JOIN statuses s ON s.id=i.status_id WHERE key='ABC-2'`, "In Review|doing")
	e.expect(`SELECT u.hq_username||'|'||u.kind FROM issues i JOIN users u ON u.id=i.assignee_id WHERE key='ABC-2'`, "bob|placeholder")
	e.expect(`SELECT p.key FROM issues i JOIN issues p ON p.id=i.epic_id WHERE i.key='ABC-2'`, "ABC-1")
	e.expect(`SELECT p.key FROM issues i JOIN issues p ON p.id=i.parent_id WHERE i.key='ABC-3'`, "ABC-2")
	e.expect(`SELECT string_agg(c.body, ',' ORDER BY c.id) FROM comments c`, "一,二,三")
	e.expect(`SELECT count(*) FROM worklogs`, "1")
	e.expect(`SELECT url FROM remote_links`, "https://example.test/x")
	e.expect(`SELECT source||'|'||(items->0->>'toText') FROM changes`, "import|In Review")
	e.expect(`SELECT count(*) FROM issue_versions`, "1")
	e.expect(`SELECT count(*) FROM notifications`, "0")
	e.expect(`SELECT string_agg(f.name||'='||(i.custom->>f.id::text), ';' ORDER BY f.name) FROM issues i, custom_fields f WHERE i.key='ABC-2' AND i.custom ? f.id::text`,
		`外掛欄位={"odd":1};客戶=甲公司`)
	e.expect(`SELECT options->0->>'value' FROM custom_fields WHERE name='客戶'`, "甲公司")
	path := e.query(`SELECT path FROM attachments WHERE filename='規格.txt'`)
	if data, err := os.ReadFile(filepath.Join(e.s.Files, path)); err != nil || string(data) != "內容" {
		t.Fatal(string(data), err)
	}
	// 受限內容不保存；範圍外只存參照
	e.expect(`SELECT count(*) FROM issues WHERE key='ABC-4'`, "0")
	e.expect(`SELECT count(*) FROM comments WHERE body LIKE '%機密%'`, "0")
	if run.Summary.Counts["comment"].Skipped != 1 {
		t.Error("受限留言應列入略過")
	}
	e.expect(`SELECT ref_only::text||'|'||summary||'|'||description FROM issues WHERE key='OUT-7'`, "true|範圍外|")
	e.expect(`SELECT t.key||'>'||s.key FROM issue_links l JOIN issues t ON t.id=l.source_id JOIN issues s ON s.id=l.target_id`, "ABC-2>OUT-7")
	// 新專案沒有任何成員
	e.expect(`SELECT count(*) FROM project_role_actors`, "0")

	// 重跑不產生重複
	before := e.total()
	again := e.run("import")
	if got := again.Summary.Counts["issue"]; got.Unchanged != 3 || got.OK != 0 {
		t.Fatalf("%+v", got)
	}
	if after := e.total(); after != before {
		t.Fatalf("重跑後筆數改變\n%s\n%s", before, after)
	}

	// 總部改了內容：更新本地沒改過的；本地改過的保留
	e.hq.Lock()
	for _, key := range []string{"ABC-1", "ABC-2"} {
		e.hq.Issues[key].Fields["summary"] = "總部新標題"
		e.hq.Issues[key].Fields["updated"] = "2026-04-01T10:00:00.000+0800"
	}
	e.hq.Unlock()
	if _, err := e.pool.Exec(context.Background(), `INSERT INTO changes (issue_id, actor_id, source, items) SELECT id, $1, 'user', '[]' FROM issues WHERE key='ABC-1'`, e.admin); err != nil {
		t.Fatal(err)
	}
	third := e.run("import")
	e.expect(`SELECT summary FROM issues WHERE key='ABC-1'`, "史詩")
	e.expect(`SELECT summary FROM issues WHERE key='ABC-2'`, "總部新標題")
	if got := third.Summary.Counts["issue"]; got.Skipped != 2 || got.OK != 1 {
		t.Fatalf("%+v", got)
	}
}

func TestResumeAfterFailure(t *testing.T) {
	e := setup(t)
	e.hq.Fail["/secure/attachment/500"] = 500
	e.hq.Fail["/rest/api/2/issue/ABC-3"] = 503
	run := e.run("import")
	if run.Status != "done" || run.Summary.Counts["attachment"] == nil || run.Summary.Counts["attachment"].Failed != 1 || run.Summary.Counts["issue"].Failed != 1 {
		t.Fatalf("%+v %s", run.Summary.Counts, run.Error)
	}
	items, err := e.s.Items(context.Background(), run.ID)
	if err != nil || len(items) == 0 {
		t.Fatal(err)
	}
	var reported []string
	for _, i := range items {
		if i.Outcome == "failed" {
			reported = append(reported, i.Kind+":"+i.Key)
		}
	}
	if strings.Join(reported, " ") != "attachment:ABC-2 issue:ABC-3" {
		t.Fatal(reported)
	}
	e.hq.Lock()
	clear(e.hq.Fail)
	e.hq.Unlock()
	again := e.run("import")
	if got := again.Summary.Counts["issue"]; got.Failed != 0 || got.OK != 2 || got.Unchanged != 1 {
		t.Fatalf("%+v", got)
	}
	e.expect(`SELECT count(*) FROM attachments`, "1")
	e.expect(`SELECT count(*) FROM issues WHERE key LIKE 'ABC-%'`, "3")
}

func TestScopeGrowsAndRefBecomesIssue(t *testing.T) {
	e := setup(t)
	e.run("import")
	id := e.query(`SELECT id FROM issues WHERE key='OUT-7'`)
	e.hq.Lock()
	e.hq.Projects["OUT"] = M{"id": "1OUT", "key": "OUT", "name": "Out"}
	e.hq.Issues["OUT-7"].OutOfScope = false
	e.hq.Unlock()
	ctx := context.Background()
	if _, err := e.s.Request(ctx, e.admin, "import", []string{"OUT"}, ""); err != nil {
		t.Fatal(err)
	}
	if err := e.s.RunPending(ctx); err != nil {
		t.Fatal(err)
	}
	e.expect(`SELECT ref_only::text FROM issues WHERE id=`+id, "false")
	e.expect(`SELECT count(*) FROM issues WHERE key='OUT-7'`, "1")
	e.expect(`SELECT count(*) FROM issue_links WHERE target_id=`+id, "1")
	e.expect(`SELECT name FROM projects WHERE key='OUT'`, "Out")
}

func TestPreviewWindowAndToken(t *testing.T) {
	e := setup(t)
	run := e.run("preview")
	p := run.Summary.Preview
	if run.Status != "done" || p == nil || p.Issues != 4 || p.Attachments != 1 || p.AttachmentBytes != 6 {
		t.Fatalf("%+v %s", p, run.Error)
	}
	e.expect(`SELECT count(*) FROM issues`, "0")
	e.expect(`SELECT count(*) FROM projects`, "0")

	// 時段外保持排隊
	e.s.Window = "22:00-07:00"
	noon := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	e.s.Now = func() time.Time { return noon }
	if waiting := e.run("import"); waiting.Status != "queued" {
		t.Fatal(waiting.Status)
	}
	e.s.Now = func() time.Time { return noon.Add(11 * time.Hour) }
	if err := e.s.RunPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.expect(`SELECT status FROM import_runs ORDER BY id DESC LIMIT 1`, "done")

	// 權杖失效：停止，不動本地資料
	before := e.query(`SELECT count(*) FROM issues`)
	e.s.Token = "revoked"
	failed := e.run("import")
	if failed.Status != "failed" || failed.Error != "unauthorized" {
		t.Fatal(failed.Status, failed.Error)
	}
	e.expect(`SELECT count(*) FROM issues`, before)
}

func TestScope(t *testing.T) {
	got, err := importer.Scope([]string{"ABC"}, "")
	if err != nil || got != `project in ("ABC") AND (resolution IS EMPTY OR updated >= -104w) ORDER BY created ASC` {
		t.Fatal(got, err)
	}
	for _, bad := range []string{"a) OR (project = X", `"`, "x ORDER BY key", "((a)"} {
		if _, err := importer.Scope([]string{"ABC"}, bad); err == nil {
			t.Error("應拒絕", bad)
		}
	}
	if _, err := importer.Scope([]string{`A") OR ("`}, ""); err == nil {
		t.Error("應拒絕專案代碼")
	}
}

func TestRebuildWorkflow(t *testing.T) {
	e := setup(t)
	open, review, closed := status("10", "Open", "new"), status("20", "In Review", "indeterminate"), status("30", "Closed", "done")
	e.hq.TypeStatuses = map[string][]M{"ABC": {{"id": "tStory", "name": "Story", "statuses": []M{open, review, closed}}}}
	e.hq.Transitions = map[string][]M{"20": {{"id": "31", "name": "結案", "to": closed, "fields": M{"resolution": M{"required": true}, "customfield_9": M{"required": true}}}}}
	e.run("import")
	run := e.run("workflow")
	if run.Status != "done" || run.Summary.Counts["workflow"] == nil || run.Summary.Counts["workflow"].OK != 1 {
		items, _ := e.s.Items(context.Background(), run.ID)
		t.Fatalf("%+v %+v %s", run.Summary.Counts["workflow"], items, run.Error)
	}
	const draft = `FROM workflows WHERE name='ABC Story（總部重建）'`
	// 已發布版本沒有轉換；草稿逐一標示證據
	e.expect(`SELECT jsonb_array_length(definition->'transitions') `+draft, "0")
	e.expect(`SELECT string_agg((t->>'name')||'|'||coalesce(t->>'unverified','false')||'|'||(t->>'evidence'), ';' ORDER BY t->>'name') FROM (SELECT jsonb_array_elements(draft->'transitions') t `+draft+`) x`,
		"結案|false|總部可用轉換（取樣 ABC-2）;轉為 In Review|true|僅見於變更歷史（1 次）")
	e.expect(`SELECT draft->'transitions'->0->'screen'->0->>'field' `+draft, "resolutionId")
	e.expect(`SELECT name FROM statuses WHERE id=(SELECT (draft->>'initial')::bigint `+draft+`)`, "Open")
	// Open、Closed 沒有取樣到可用轉換
	e.expect(`SELECT jsonb_array_length(draft->'unverifiedStatuses') `+draft, "2")
	items, err := e.s.Items(context.Background(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	var reasons []string
	for _, i := range items {
		reasons = append(reasons, i.Reason)
	}
	if !strings.Contains(strings.Join(reasons, ";"), "狀態「Closed」沒有任何離開的轉換") {
		t.Fatal(reasons)
	}
	for _, r := range e.hq.Requests {
		if !strings.HasPrefix(r, "GET ") {
			t.Fatal("發出寫入請求", r)
		}
	}
}

func TestImportBoards(t *testing.T) {
	e := setup(t)
	columns := []M{{"name": "待辦", "statuses": []M{{"id": "10"}}}, {"name": "審查", "statuses": []M{{"id": "20"}}, "max": 3}}
	sprint := func(id int, name, state string) M {
		return M{"id": id, "name": name, "state": state, "originBoardId": 1, "startDate": when, "endDate": when, "goal": "g"}
	}
	e.hq.Boards = []M{{"id": 1, "name": "團隊看板", "type": "scrum", "project": "ABC", "filter": "f1", "columns": columns,
		"sprints": []M{sprint(11, "舊", "closed"), sprint(12, "現在", "active"), sprint(13, "下一個", "future")},
		"issues":  []string{"ABC-3", "ABC-2", "ABC-1"}},
		{"id": 2, "name": "壞篩選", "type": "kanban", "project": "ABC", "filter": "missing", "columns": columns, "issues": []string{}}}
	e.hq.Filters = map[string]string{"f1": "project = ABC ORDER BY Rank"}
	e.hq.Sprint = map[string][]string{"11": {"ABC-1", "ABC-2"}, "12": {"ABC-2"}, "13": {"ABC-3"}}
	run := e.run("import")
	if run.Status != "done" || run.Summary.Counts["board"] == nil || run.Summary.Counts["board"].OK != 2 || run.Summary.Counts["sprint"].OK != 3 {
		items, _ := e.s.Items(context.Background(), run.ID)
		t.Fatalf("%+v %+v %s", run.Summary.Counts, items, run.Error)
	}
	e.expect(`SELECT jql FROM filters f JOIN boards b ON b.filter_id=f.id WHERE b.name='團隊看板'`, "project = ABC ORDER BY Rank")
	e.expect(`SELECT jql FROM filters f JOIN boards b ON b.filter_id=f.id WHERE b.name='壞篩選'`, "project = ABC")
	e.expect(`SELECT columns->1->>'wipLimit' FROM boards WHERE name='團隊看板'`, "3")
	e.expect(`SELECT string_agg(i.key||'='||coalesce(s.name,''), ',' ORDER BY i.key) FROM issues i LEFT JOIN sprints s ON s.id=i.sprint_id WHERE i.key LIKE 'ABC-%'`,
		"ABC-1=舊,ABC-2=現在,ABC-3=下一個")
	e.expect(`SELECT string_agg(key, ',' ORDER BY rank) FROM issues WHERE key LIKE 'ABC-%'`, "ABC-3,ABC-2,ABC-1")

	// 重跑：看板不覆蓋本地設定，sprint 不重複
	if _, err := e.pool.Exec(context.Background(), `UPDATE boards SET name='本地改名' WHERE name='團隊看板'`); err != nil {
		t.Fatal(err)
	}
	e.run("import")
	e.expect(`SELECT count(*) FROM boards`, "2")
	e.expect(`SELECT count(*) FROM sprints`, "3")
	e.expect(`SELECT count(*) FROM boards WHERE name='本地改名'`, "1")
	e.expect(`SELECT string_agg(key, ',' ORDER BY rank) FROM issues WHERE key LIKE 'ABC-%'`, "ABC-3,ABC-2,ABC-1")
}

// 重複匯入不可蓋掉本地對中繼資料、sprint 與匯入留言的修改；沒改過的仍跟隨總部。
func TestReimportKeepsLocalMetadata(t *testing.T) {
	e := setup(t)
	columns := []M{{"name": "待辦", "statuses": []M{{"id": "10"}}}}
	sprint := func(id int, name, state string) M {
		return M{"id": id, "name": name, "state": state, "originBoardId": 1, "startDate": when, "endDate": when, "goal": "g"}
	}
	e.hq.Boards = []M{{"id": 1, "name": "團隊看板", "type": "scrum", "project": "ABC", "filter": "missing", "columns": columns,
		"sprints": []M{sprint(12, "現在", "active"), sprint(13, "下一個", "future")}, "issues": []string{}}}
	e.hq.Sprint = map[string][]string{"12": {"ABC-2"}}
	e.run("import")
	// 本地新建的狀態併入同類別欄位，卡片才看得到
	e.expect(`SELECT jsonb_array_length(columns->0->'statusIds') > 1 FROM boards`, "true")
	exec := func(sql string) {
		t.Helper()
		if _, err := e.pool.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE sprints SET state='closed', completed_at=now() WHERE name='現在'`)
	exec(`UPDATE issues SET sprint_id=NULL`)
	exec(`UPDATE versions SET released=true, release_date='2027-01-01'`)
	exec(`UPDATE projects SET name='本地名稱' WHERE key='ABC'`)
	exec(`UPDATE comments SET body='本地修改' WHERE body='一'`)
	before := e.query(`SELECT description FROM projects WHERE key='ABC'`)
	e.hq.Boards[0]["sprints"] = []M{sprint(12, "現在", "active"), sprint(13, "改名", "future")}
	// 總部的新成員不可掉進本地已完成的 sprint
	e.hq.Sprint["12"] = []string{"ABC-2", "ABC-3"}
	if run := e.run("import"); run.Status != "done" {
		t.Fatal(run.Error)
	}
	e.expect(`SELECT string_agg(name||'='||state, ',' ORDER BY id) FROM sprints`, "現在=closed,改名=future")
	e.expect(`SELECT count(*) FROM issues WHERE sprint_id IS NOT NULL`, "0")
	e.expect(`SELECT bool_and(released) FROM versions`, "true")
	e.expect(`SELECT name FROM projects WHERE key='ABC'`, "本地名稱")
	e.expect(`SELECT description FROM projects WHERE key='ABC'`, before)
	e.expect(`SELECT count(*) FROM comments WHERE body='本地修改'`, "1")
	e.expect(`SELECT count(*) FROM comments`, "3")
}
