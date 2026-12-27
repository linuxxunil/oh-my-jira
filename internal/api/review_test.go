package api_test

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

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
