package api_test

import (
	"context"
	"encoding/csv"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// index 把待索引的變更寫入 OpenSearch 並立即刷新。
func (e *env) index() {
	e.t.Helper()
	ctx := context.Background()
	if err := e.search.Drain(ctx); err != nil {
		e.t.Fatal(err)
	}
	e.refresh()
}

func (e *env) refresh() {
	e.t.Helper()
	res, err := http.Post(e.search.URL+"/"+e.search.Index+"/_refresh", "application/json", nil)
	if err != nil {
		e.t.Fatal(err)
	}
	res.Body.Close()
}

func withSearch(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	if e.search == nil {
		t.Skip("未設定 OHJ_TEST_OPENSEARCH_URL")
	}
	if err := e.search.Ensure(context.Background()); err != nil {
		t.Fatal(err)
	}
	return e
}

type results struct {
	Issues []struct {
		Key, Summary string
	} `json:"issues"`
	Total int    `json:"total"`
	Next  string `json:"next"`
}

func (c *client) search(query string) []string {
	c.e.t.Helper()
	var r results
	c.must("POST", "/api/search", map[string]any{"jql": query}, &r)
	keys := []string{}
	for _, i := range r.Issues {
		keys = append(keys, i.Key)
	}
	if r.Total != len(keys) {
		c.e.t.Fatalf("%q：總數 %d 與結果 %v 不符", query, r.Total, keys)
	}
	return keys
}

func TestSearch(t *testing.T) {
	e := withSearch(t)
	amy, bob, types, ids := project(e)
	admin := e.admin()
	var version, component, field struct{ ID int64 }
	admin.must("POST", "/api/projects/ABC/versions", map[string]any{"name": "1.0", "released": true}, &version)
	admin.must("POST", "/api/projects/ABC/components", map[string]any{"name": "登入模組"}, &component)
	admin.must("POST", "/api/admin/custom-fields", map[string]any{"name": "客戶", "type": "text"}, &field)

	a := amy.create(types["Bug"], map[string]any{"summary": "登入頁面跑版 LoginPage", "description": "在小螢幕", "labels": []string{"UI"},
		"assigneeId": ids["bob"], "priorityId": 1, "duedate": "2027-01-10", "fixVersionIds": []int64{version.ID}, "componentIds": []int64{component.ID}, "cf_" + itoa(field.ID): "台北客戶甲"})
	b := amy.create(types["Task"], map[string]any{"summary": "匯出報表", "priorityId": 4})
	bob.must("POST", "/api/issues/"+b.Key+"/comments", map[string]any{"body": "需要支援繁體中文欄位"}, nil)
	admin.must("POST", "/api/projects", map[string]any{"key": "SEC", "name": "機密"}, nil)
	var cfg struct{ Types []struct{ ID int64 } }
	admin.must("GET", "/api/projects/SEC/config", nil, &cfg)
	var hidden issueJSON
	admin.must("POST", "/api/issues", map[string]any{"projectKey": "SEC", "typeId": cfg.Types[2].ID, "fields": map[string]any{"summary": "登入秘密"}}, &hidden)
	e.index()

	check := func(query string, want ...string) {
		t.Helper()
		got := amy.search(query)
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%q = %v，期望 %v", query, got, want)
		}
	}
	A, B := a.Key, b.Key
	check(``, A, B)
	check(`text ~ "登入"`, A)        // 兩個中文字
	check(`summary ~ "版"`, A)      // 單一中文字
	check(`summary ~ "ginpa"`, A)  // 英文子字串、不分大小寫
	check(`text ~ "繁體中文欄位"`, B)    // 留言內容
	check(`text ~ "台北客戶"`, A)      // 自訂文字欄位
	check(`summary ~ "頁面 跑版"`, A)  // 多詞
	check(`summary ~ "\"頁面 跑版\""`) // 片語需連續
	check(`summary !~ "登入"`, B)
	check(`project = ABC AND type = bug`, A)
	check(`project in (abc) AND NOT type = Bug`, B)
	check(`assignee = bob`, A)
	check(`assignee != amy`, A) // 依 Jira 慣例不含未指派
	check(`assignee is EMPTY`, B)
	check(`assignee = EMPTY OR assignee = "Bob Wang"`, A, B)
	check(`reporter = currentUser()`, A, B)
	check(`labels = ui`, A)
	check(`component = 登入模組`, A)
	check(`fixVersion in releasedVersions()`, A)
	check(`fixVersion = 1.0`, A)
	check(`priority > Medium`, A)
	check(`priority <= Medium`, B)
	check(`resolution = Unresolved AND statusCategory = "To Do"`, A, B)
	check(`status = 待辦`, A, B)
	check(`due >= "2027-01-01" AND due <= "2027-01-31"`, A)
	check(`due is empty`, B)
	check(`created >= -1h`, A, B)
	check(`created >= startOfDay() AND updated <= endOfDay()`, A, B)
	check(`created < -1d`)
	check(`key = `+A, A)
	check(`客戶 ~ "客戶甲"`, A)
	check(`text ~ "秘密"`) // 無權限的專案
	if got := admin.search(`text ~ "秘密"`); len(got) != 1 {
		t.Error("管理員應看得到", got)
	}
	if got := amy.search(`project = ABC ORDER BY priority DESC`); !slices.Equal(got, []string{A, B}) {
		t.Error("priority DESC", got)
	}
	if got := amy.search(`ORDER BY key ASC`); !slices.Equal(got, []string{A, B}) {
		t.Error("key ASC", got)
	}
	for query, code := range map[string]string{
		`status = 不存在`: "jql_unknown_value", `project = SEC`: "jql_unknown_value", `foo = 1`: "jql_unknown_field",
		`status was 待辦`: "jql_unsupported", `assignee = someFunc()`: "jql_unsupported", `ORDER BY foo`: "jql_unsupported",
	} {
		amy.expect(400, code, "POST", "/api/search", map[string]any{"jql": query})
	}

	// 分頁
	var page results
	amy.must("POST", "/api/search", map[string]any{"jql": "ORDER BY key", "pageSize": 1}, &page)
	var second results
	amy.must("POST", "/api/search", map[string]any{"jql": "ORDER BY key", "pageSize": 1, "cursor": page.Next}, &second)
	if page.Total != 2 || len(second.Issues) != 1 || second.Issues[0].Key != B {
		t.Fatalf("分頁：%+v %+v", page, second)
	}

	// 權限移除立即生效
	var actors []struct {
		ID     int64
		UserID *int64 `json:"user_id"`
	}
	admin.must("GET", "/api/projects/ABC/actors", nil, &actors)
	for _, x := range actors {
		if x.UserID != nil && *x.UserID == ids["amy"] {
			admin.must("DELETE", "/api/projects/ABC/actors/"+itoa(x.ID), nil, nil)
		}
	}
	check(``)
}

func TestSearchOutageAndRebuild(t *testing.T) {
	e := withSearch(t)
	amy, _, types, _ := project(e)
	ctx := context.Background()
	a := amy.create(types["Task"], map[string]any{"summary": "原始摘要"})
	e.index()

	// 搜尋服務中斷：明確回報錯誤，其他操作照常，恢復後補上
	good := e.search.URL
	e.search.URL = "http://127.0.0.1:1"
	amy.expect(503, "search_unavailable", "POST", "/api/search", map[string]any{"jql": ""})
	amy.must("PATCH", "/api/issues/"+a.Key, map[string]any{"changes": map[string]any{"summary": "中斷期間修改"}}, nil)
	if err := e.search.Drain(ctx); err == nil {
		t.Fatal("中斷時應回報錯誤")
	}
	e.search.URL = good
	e.index()
	if got := amy.search(`summary ~ "中斷期間"`); len(got) != 1 {
		t.Fatal("恢復後應可搜到新內容", got)
	}

	// 舊版本不覆蓋新版本
	var version int64
	if err := e.pool.QueryRow(ctx, `SELECT version FROM issues WHERE id=$1`, a.ID).Scan(&version); err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest("PUT", good+"/"+e.search.Index+"/_doc/"+itoa(a.ID)+"?version=1&version_type=external_gte", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 409 {
		t.Fatal("舊版本應被拒絕", res.StatusCode)
	}

	// 重建：期間的修改不遺失
	b := amy.create(types["Task"], map[string]any{"summary": "重建前"})
	done := make(chan error)
	go func() { done <- e.search.Rebuild(ctx) }()
	amy.must("PATCH", "/api/issues/"+b.Key, map[string]any{"changes": map[string]any{"summary": "重建期間修改"}}, nil)
	if err := e.search.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	e.index()
	if got := amy.search(`summary ~ "重建期間"`); len(got) != 1 {
		t.Fatal("重建期間的修改遺失", got)
	}
	if got := amy.search(``); len(got) != 2 {
		t.Fatal(got)
	}

	// 一致性比對找出缺漏並補上
	req, _ = http.NewRequest("DELETE", good+"/"+e.search.Index+"/_doc/"+itoa(a.ID)+"?refresh=true", nil)
	if res, err = http.DefaultClient.Do(req); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	n, err := e.search.Check(ctx)
	if err != nil || n != 1 {
		t.Fatal("應找出 1 筆不一致", n, err)
	}
	// 刪除後的文件版本號仍在，需以同版本以上寫回
	e.index()
	if got := amy.search(``); len(got) != 2 {
		t.Fatal("比對後應補上", got)
	}
	var status struct {
		Available         bool
		Issues, Documents int
		Pending           int
	}
	e.admin().must("GET", "/api/admin/search", nil, &status)
	if !status.Available || status.Issues != 2 || status.Documents != 2 || status.Pending != 0 {
		t.Fatalf("%+v", status)
	}
}

func TestFilters(t *testing.T) {
	e := newEnv(t)
	amy, bob, _, ids := project(e)
	admin := e.admin()
	var group, filter struct{ ID int64 }
	admin.must("POST", "/api/admin/groups", map[string]any{"name": "研發"}, &group)
	amy.expect(400, "jql_syntax", "POST", "/api/filters", map[string]any{"name": "壞", "jql": "a ="})
	amy.must("POST", "/api/filters", map[string]any{"name": "我的", "jql": "assignee = currentUser()"}, &filter)
	visible := func(c *client) int {
		var list []struct{ ID int64 }
		c.must("GET", "/api/filters", nil, &list)
		return len(list)
	}
	if visible(bob) != 0 {
		t.Fatal("未分享不應可見")
	}
	bob.expect(404, "not_found", "PUT", "/api/filters/"+itoa(filter.ID), map[string]any{"name": "改", "jql": ""})
	amy.must("PUT", "/api/filters/"+itoa(filter.ID), map[string]any{"name": "我的", "jql": "", "groupIds": []int64{group.ID}}, nil)
	if visible(bob) != 0 {
		t.Fatal("非群組成員不應可見")
	}
	admin.must("POST", "/api/admin/groups/"+itoa(group.ID)+"/members/"+itoa(ids["bob"]), nil, nil)
	if visible(bob) != 1 {
		t.Fatal("群組成員應可見")
	}
	bob.must("PUT", "/api/filters/"+itoa(filter.ID)+"/favourite", nil, nil)
	bob.expect(404, "not_found", "DELETE", "/api/filters/"+itoa(filter.ID), nil)
	amy.must("DELETE", "/api/filters/"+itoa(filter.ID), nil, nil)
}

func TestBulkAndExport(t *testing.T) {
	e := withSearch(t)
	amy, bob, types, ids := project(e)
	admin := e.admin()
	a := amy.create(types["Task"], map[string]any{"summary": "=HYPERLINK(\"x\")", "labels": []string{"old"}})
	b := amy.create(types["Task"], map[string]any{"summary": "含,逗號"})
	admin.must("POST", "/api/projects", map[string]any{"key": "SEC", "name": "機密"}, nil)
	var cfg struct{ Types []struct{ ID int64 } }
	admin.must("GET", "/api/projects/SEC/config", nil, &cfg)
	var hidden issueJSON
	admin.must("POST", "/api/issues", map[string]any{"projectKey": "SEC", "typeId": cfg.Types[2].ID, "fields": map[string]any{"summary": "秘密"}}, &hidden)

	type result struct {
		Succeeded []string
		Failed    []struct{ Key, Code string }
	}
	var r result
	amy.must("POST", "/api/bulk", map[string]any{"keys": []string{a.Key, b.Key, hidden.Key}, "addLabels": []string{"batch"}, "changes": map[string]any{"assigneeId": ids["bob"]}}, &r)
	if !slices.Equal(r.Succeeded, []string{a.Key, b.Key}) || len(r.Failed) != 1 || r.Failed[0].Code != "not_found" {
		t.Fatalf("%+v", r)
	}
	var view struct{ Issue struct{ Labels []string } }
	bob.must("GET", "/api/issues/"+a.Key, nil, &view)
	if !slices.Equal(view.Issue.Labels, []string{"batch", "old"}) {
		t.Fatal(view.Issue.Labels)
	}
	// 批次轉換：不能轉換的逐筆回報
	amy.must("POST", "/api/issues/"+a.Key+"/transitions", map[string]any{"transitionId": "done", "fields": map[string]any{}}, nil)
	amy.must("POST", "/api/bulk", map[string]any{"keys": []string{a.Key, b.Key}, "toStatus": 2}, &r)
	if !slices.Equal(r.Succeeded, []string{b.Key}) || len(r.Failed) != 1 || r.Failed[0].Code != "transition_unavailable" {
		t.Fatalf("%+v", r)
	}

	e.index()
	status, body := amy.do("GET", "/api/search/export?jql=ORDER+BY+key", nil)
	if status != 200 {
		t.Fatal(status, body)
	}
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(body, "\uFEFF"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[1][2] != `'=HYPERLINK("x")` || rows[2][2] != "含,逗號" {
		t.Fatalf("%q", rows)
	}
	if strings.Contains(body, "秘密") {
		t.Fatal("匯出洩漏無權限議題")
	}
}
