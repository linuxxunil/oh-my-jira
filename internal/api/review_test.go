package api_test

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/linuxxunil/oh-my-jira/internal/notify"
)

func TestBoardCleanup(t *testing.T) {
	e := withSearch(t)
	amy, _, types, _ := project(e)
	admin := e.admin()
	issue := amy.create(types["Task"], map[string]any{"summary": "在 sprint 裡"})
	var first, second, sprint struct{ ID int64 }
	admin.must("POST", "/api/boards", map[string]any{"name": "同名", "type": "scrum", "projectKey": "ABC"}, &first)
	admin.must("POST", "/api/boards/"+itoa(first.ID)+"/sprints", map[string]any{}, &sprint)
	amy.must("PUT", "/api/issues/"+issue.Key+"/schedule", map[string]any{"sprint": sprint.ID}, nil)

	// 同名看板不可改到前一個看板的篩選器
	admin.must("POST", "/api/projects", map[string]any{"key": "OTH", "name": "其他"}, nil)
	admin.must("POST", "/api/boards", map[string]any{"name": "同名", "type": "kanban", "projectKey": "OTH"}, &second)
	var view struct {
		Board struct {
			Jql      string
			FilterId int64
		}
	}
	admin.must("GET", "/api/boards/"+itoa(first.ID), nil, &view)
	if view.Board.Jql != "project = ABC" {
		t.Errorf("第一個看板的篩選器被改成 %q", view.Board.Jql)
	}
	// 使用中的篩選器不能刪除，且要有可理解的錯誤
	admin.expect(409, "filter_in_use", "DELETE", "/api/filters/"+itoa(view.Board.FilterId), nil)
	// 含 sprint 議題的看板可以刪除，議題保留
	admin.must("DELETE", "/api/boards/"+itoa(first.ID), nil, nil)
	amy.must("GET", "/api/issues/"+issue.Key, nil, nil)
}

func TestSprintOfHiddenBoard(t *testing.T) {
	e := withSearch(t)
	amy, _, types, _ := project(e)
	admin := e.admin()
	issue := amy.create(types["Task"], map[string]any{"summary": "甲"})
	admin.must("POST", "/api/projects", map[string]any{"key": "SEC", "name": "機密"}, nil)
	var board, sprint struct{ ID int64 }
	admin.must("POST", "/api/boards", map[string]any{"name": "祕密看板", "type": "scrum", "projectKey": "SEC"}, &board)
	admin.must("POST", "/api/boards/"+itoa(board.ID)+"/sprints", map[string]any{}, &sprint)
	amy.expect(400, "invalid_value", "PUT", "/api/issues/"+issue.Key+"/schedule", map[string]any{"sprint": sprint.ID})
}

func TestHistoryHidesInvisibleIssueKeys(t *testing.T) {
	e := newEnv(t)
	amy, _, types, _ := project(e)
	admin := e.admin()
	mine := amy.create(types["Task"], map[string]any{"summary": "看得到"})
	admin.must("POST", "/api/projects", map[string]any{"key": "SEC", "name": "機密"}, nil)
	var cfg struct {
		Types []struct {
			ID   int64
			Name string
		}
	}
	admin.must("GET", "/api/projects/SEC/config", nil, &cfg)
	secType := map[string]int64{}
	for _, v := range cfg.Types {
		secType[v.Name] = v.ID
	}
	var epic, other struct {
		ID  int64
		Key string
	}
	admin.must("POST", "/api/issues", map[string]any{"projectKey": "SEC", "typeId": secType["Epic"], "fields": map[string]any{"summary": "祕密 epic"}}, &epic)
	admin.must("POST", "/api/issues", map[string]any{"projectKey": "SEC", "typeId": secType["Task"], "fields": map[string]any{"summary": "祕密"}}, &other)
	var lookups struct{ LinkTypes []struct{ ID int64 } }
	admin.must("GET", "/api/lookups", nil, &lookups)
	admin.must("POST", "/api/issues/"+mine.Key+"/links", map[string]any{"typeId": lookups.LinkTypes[0].ID, "targetKey": other.Key, "outward": true}, nil)
	admin.must("PATCH", "/api/issues/"+mine.Key, map[string]any{"changes": map[string]any{"epicId": epic.ID}}, nil)

	_, visible := admin.do("GET", "/api/issues/"+mine.Key+"/history", nil)
	if !strings.Contains(visible, other.Key) || !strings.Contains(visible, epic.Key) {
		t.Fatalf("管理員應看得到完整歷史：%s", visible)
	}
	_, hidden := amy.do("GET", "/api/issues/"+mine.Key+"/history", nil)
	if strings.Contains(hidden, "SEC-") {
		t.Errorf("歷史洩漏無權瀏覽的 issue 編號：%s", hidden)
	}
}

func TestNoMailAfterAccessRevoked(t *testing.T) {
	e := newEnv(t)
	amy, _, types, ids := project(e)
	admin := e.admin()
	amy.create(types["Task"], map[string]any{"summary": "收回權限", "assigneeId": ids["bob"]})
	var actors []struct {
		ID     int64
		UserID *int64 `json:"user_id"`
	}
	admin.must("GET", "/api/projects/ABC/actors", nil, &actors)
	for _, a := range actors {
		if a.UserID != nil && *a.UserID == ids["bob"] {
			admin.must("DELETE", "/api/projects/ABC/actors/"+itoa(a.ID), nil, nil)
		}
	}
	sender := &fakeSender{}
	if err := notify.SendDue(context.Background(), e.pool, sender, "http://ohj.test"); err != nil {
		t.Fatal(err)
	}
	if len(sender.sent) != 0 {
		t.Errorf("權限收回後仍寄出：%q", sender.sent)
	}
}

func TestLockoutUnderParallelGuesses(t *testing.T) {
	e := newEnv(t)
	var wg sync.WaitGroup
	var checked atomic.Int32
	for range 40 {
		c := e.anon()
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, raw := c.do("POST", "/api/login", map[string]any{"username": "rescue", "password": "wrong-password"})
			if strings.Contains(raw, "invalid_credentials") {
				checked.Add(1)
			}
		}()
	}
	wg.Wait()
	if n := checked.Load(); n > 5 {
		t.Errorf("並行嘗試讓 %d 次密碼比對通過鎖定檢查", n)
	}
}

func TestFilteredDenseLinksStayBounded(t *testing.T) {
	e := withSearch(t)
	amy, _, types, _ := project(e)
	var first issueJSON
	for n := range 24 {
		i := amy.create(types["Task"], map[string]any{"summary": "節點"})
		if n == 0 {
			first = i
		}
	}
	// 每張都連到編號較大的每一張：展開路徑數隨張數指數成長
	if _, err := e.pool.Exec(context.Background(), `INSERT INTO issue_links (type_id, source_id, target_id)
		SELECT 1, a.id, b.id FROM issues a JOIN issues b ON a.id < b.id`); err != nil {
		t.Fatal(err)
	}
	e.index()
	var st struct{ ID int64 }
	amy.must("POST", "/api/structures", map[string]any{"name": "密集"}, &st)
	base := "/api/structures/" + itoa(st.ID)
	amy.must("POST", base+"/nodes", map[string]any{"kind": "issue", "issueKey": first.Key}, nil)
	amy.must("POST", base+"/nodes", map[string]any{"kind": "extend", "config": map[string]any{"relations": []string{"link:1"}, "depth": 20}}, nil)
	amy.must("POST", base+"/nodes", map[string]any{"kind": "filter", "config": map[string]any{"jql": `summary ~ "不存在的字"`}}, nil)
	var v struct{ Forest struct{ Truncated bool } }
	start := time.Now()
	amy.must("GET", base, nil, &v)
	if d := time.Since(start); d > 3*time.Second || !v.Forest.Truncated {
		t.Errorf("耗時 %v，truncated=%v", d, v.Forest.Truncated)
	}
}

func TestLinkMoveNeedsBothSides(t *testing.T) {
	e := newEnv(t)
	amy, _, types, ids := project(e)
	admin := e.admin()
	child := amy.create(types["Task"], map[string]any{"summary": "子"})
	target := amy.create(types["Task"], map[string]any{"summary": "新父"})
	admin.must("POST", "/api/projects", map[string]any{"key": "RO", "name": "唯讀"}, nil)
	var roles []struct {
		ID   int64
		Name string
	}
	admin.must("GET", "/api/roles", nil, &roles)
	admin.must("POST", "/api/projects/RO/actors", map[string]any{"roleId": roles[2].ID, "userId": ids["amy"]}, nil)
	var cfg struct {
		Types []struct {
			ID   int64
			Name string
		}
	}
	admin.must("GET", "/api/projects/RO/config", nil, &cfg)
	var old issueJSON
	admin.must("POST", "/api/issues", map[string]any{"projectKey": "RO", "typeId": cfg.Types[2].ID, "fields": map[string]any{"summary": "舊父"}}, &old)
	admin.must("POST", "/api/issues/"+old.Key+"/links", map[string]any{"typeId": 1, "targetKey": child.Key, "outward": true}, nil)

	var st struct{ ID int64 }
	amy.must("POST", "/api/structures", map[string]any{"name": "連結"}, &st)
	base := "/api/structures/" + itoa(st.ID)
	amy.must("POST", base+"/nodes", map[string]any{"kind": "issue", "issueKey": old.Key}, nil)
	amy.must("POST", base+"/nodes", map[string]any{"kind": "issue", "issueKey": target.Key}, nil)
	amy.must("POST", base+"/nodes", map[string]any{"kind": "extend", "config": map[string]any{"relations": []string{"link:1"}}}, nil)
	amy.expect(403, "forbidden", "POST", base+"/move", map[string]any{"rowId": amy.row(st.ID, "子"), "targetId": amy.row(st.ID, "新父"), "zone": "inside"})
	var links int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM issue_links WHERE deleted_at IS NULL`).Scan(&links); err != nil || links != 1 {
		t.Errorf("拒絕後連結數 %d（應維持 1）%v", links, err)
	}
}

func TestImportRequestsAreAdminOnly(t *testing.T) {
	e := newEnv(t)
	amy, admin := e.login("amy", "amy-pass"), e.admin()
	amy.expect(403, "forbidden", "GET", "/api/admin/imports", nil)
	amy.expect(403, "forbidden", "POST", "/api/admin/imports", map[string]any{"mode": "import", "projects": []string{"ABC"}})
	// 測試環境未設定總部網址
	admin.expect(503, "hq_not_configured", "POST", "/api/admin/imports", map[string]any{"mode": "import", "projects": []string{"ABC"}})
}

func TestUnconfirmedRebuildCannotBeAssigned(t *testing.T) {
	e := newEnv(t)
	admin := e.admin()
	admin.expect(200, "", "POST", "/api/projects", map[string]any{"key": "WF", "name": "WF"})
	var id int64
	if err := e.pool.QueryRow(context.Background(), `INSERT INTO workflows (name, definition, draft)
		VALUES ('重建', '{"statuses":[1],"initial":1,"transitions":[]}', '{"statuses":[1],"initial":1,"transitions":[]}') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	admin.expect(409, "workflow_unverified", "PUT", "/api/projects/WF/workflows", map[string]any{"typeId": nil, "workflowId": id})
}

// 匯入看板時用來檢查總部篩選條件本地能否執行。
func TestJQLValidate(t *testing.T) {
	e := newEnv(t)
	admin := e.admin()
	admin.expect(200, "", "POST", "/api/projects", map[string]any{"key": "ABC", "name": "ABC"})
	ctx := context.Background()
	for _, good := range []string{"project = ABC ORDER BY Rank", "project = ABC AND assignee = currentUser() AND sprint in openSprints()", "project = ABC AND resolution IS EMPTY"} {
		if err := e.search.Validate(ctx, good); err != nil {
			t.Error(good, err)
		}
	}
	for _, bad := range []string{"project = NOPE", "issueFunction in subtasksOf('x')", "project = "} {
		if err := e.search.Validate(ctx, bad); err == nil {
			t.Error("應回報不支援", bad)
		}
	}
}

func TestWritebackRefusedInDev(t *testing.T) {
	e := newEnv(t)
	admin := e.admin()
	admin.expect(503, "hq_not_configured", "POST", "/api/admin/imports", map[string]any{"mode": "push", "projects": []string{"ABC"}})
	admin.expect(400, "required", "PUT", "/api/admin/writeback/projects/ABC", map[string]any{"enabled": true})
	admin.expect(404, "not_found", "PUT", "/api/admin/writeback/projects/ABC", map[string]any{"enabled": true, "notify": "accept"})
	admin.expect(204, "", "PUT", "/api/admin/writeback", map[string]any{"paused": true})
	e.login("amy", "amy-pass").expect(403, "forbidden", "GET", "/api/admin/writeback", nil)
}

// 停在流程外狀態的 issue（例如剛匯入的）不可擋住或被無關的 workflow 變更改動。
func TestWorkflowChangesDoNotTouchUnrelatedIssues(t *testing.T) {
	e := newEnv(t)
	admin := e.admin()
	ctx := context.Background()
	admin.expect(200, "", "POST", "/api/projects", map[string]any{"key": "IMP", "name": "IMP"})
	var id, status int64
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := e.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.pool.QueryRow(ctx, `INSERT INTO statuses (name, category) VALUES ('總部狀態','doing') RETURNING id`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO issues (project_id, type_id, key, summary, status_id) SELECT p.id, t.id, 'IMP-1', 's', $1 FROM projects p
		JOIN issue_types t ON t.project_id=p.id AND t.kind='standard' WHERE p.key='IMP' LIMIT 1`, status)
	if err := e.pool.QueryRow(ctx, `INSERT INTO workflows (name, definition, draft) SELECT '別的', definition, definition FROM workflows ORDER BY id LIMIT 1 RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	admin.expect(204, "", "POST", "/api/admin/workflows/"+strconv.FormatInt(id, 10)+"/publish", map[string]any{"mapping": map[string]int{}})
	// 預設流程重新發布（沒有移除任何狀態）
	exec(`UPDATE workflows SET draft=definition WHERE id=1`)
	admin.expect(204, "", "POST", "/api/admin/workflows/1/publish", map[string]any{"mapping": map[string]int{}})
	var now int64
	if err := e.pool.QueryRow(ctx, `SELECT status_id FROM issues WHERE key='IMP-1'`).Scan(&now); err != nil || now != status {
		t.Fatal(now, err)
	}
}
