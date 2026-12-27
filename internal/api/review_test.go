package api_test

import "testing"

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
