package api_test

import (
	"net/http"
	"testing"
)

type transitionJSON struct {
	ID, Name string
	To       int64
}

func (c *client) transitions(key string) []string {
	c.e.t.Helper()
	var list []transitionJSON
	c.must("GET", "/api/issues/"+key+"/transitions", nil, &list)
	ids := []string{}
	for _, t := range list {
		ids = append(ids, t.ID)
	}
	return ids
}

func TestWorkflow(t *testing.T) {
	e := newEnv(t)
	amy, bob, types, ids := project(e)
	admin := e.admin()

	i := amy.create(types["Task"], map[string]any{"summary": "流程"})
	if got := amy.transitions(i.Key); len(got) != 2 || got[0] != "start" || got[1] != "done" {
		t.Fatal("待辦的合法轉換", got)
	}
	amy.expect(409, "transition_unavailable", "POST", "/api/issues/"+i.Key+"/transitions", map[string]any{"transitionId": "reopen"})
	var done struct {
		StatusName     string
		ResolutionName *string
	}
	amy.must("POST", "/api/issues/"+i.Key+"/transitions", map[string]any{"transitionId": "done", "fields": map[string]any{"comment": "好了"}}, &done)
	if done.StatusName != "完成" || done.ResolutionName == nil || *done.ResolutionName != "Done" {
		t.Fatalf("完成與 resolution：%+v", done)
	}
	amy.must("POST", "/api/issues/"+i.Key+"/transitions", map[string]any{"transitionId": "reopen"}, &done)
	if done.ResolutionName != nil {
		t.Fatal("重新開啟應清除 resolution")
	}

	// 自訂流程給 Bug：新狀態、條件（指派人）、驗證器、後置動作
	var review, wf struct{ ID int64 }
	admin.must("POST", "/api/admin/statuses", map[string]any{"name": "審查中", "category": "doing"}, &review)
	admin.must("POST", "/api/admin/workflows", map[string]any{"name": "Bug 流程"}, &wf)
	def := map[string]any{"statuses": []int64{1, review.ID, 3}, "initial": 1, "transitions": []map[string]any{
		{"id": "review", "name": "送審", "from": []int64{1}, "to": review.ID,
			"condition":     map[string]any{"any": []map[string]any{{"type": "assignee"}, {"type": "role", "roleId": 1}}},
			"validators":    []map[string]any{{"type": "field_required", "field": "labels"}},
			"postFunctions": []map[string]any{{"type": "assign_to_reporter"}}},
		{"id": "close", "name": "結案", "from": []int64{review.ID}, "to": 3,
			"screen":     []map[string]any{{"field": "resolutionId", "required": true}},
			"validators": []map[string]any{{"type": "subtasks_done"}}},
	}}
	path := "/api/admin/workflows/" + itoa(wf.ID)
	amy.expect(http.StatusForbidden, "", "PUT", path+"/draft", def)
	admin.must("PUT", path+"/draft", def, nil)
	admin.must("POST", path+"/publish", map[string]any{}, nil)
	admin.must("PUT", "/api/projects/ABC/workflows", map[string]any{"typeId": types["Bug"], "workflowId": wf.ID}, nil)

	bug := amy.create(types["Bug"], map[string]any{"summary": "bug", "assigneeId": ids["bob"]})
	if got := amy.transitions(bug.Key); len(got) != 0 {
		t.Fatal("非指派人不應看到送審", got)
	}
	if got := amy.transitions(i.Key); len(got) != 2 {
		t.Fatal("Task 應維持預設流程", got)
	}
	// 驗證失敗：狀態、指派人都不變
	bob.expect(400, "required", "POST", "/api/issues/"+bug.Key+"/transitions", map[string]any{"transitionId": "review"})
	var view struct {
		Issue struct {
			StatusID   int64
			AssigneeID int64
		}
	}
	bob.must("GET", "/api/issues/"+bug.Key, nil, &view)
	if view.Issue.StatusID != 1 || view.Issue.AssigneeID != ids["bob"] {
		t.Fatalf("驗證失敗後不應改變：%+v", view)
	}
	bob.must("PATCH", "/api/issues/"+bug.Key, map[string]any{"changes": map[string]any{"labels": []string{"x"}}}, nil)
	bob.must("POST", "/api/issues/"+bug.Key+"/transitions", map[string]any{"transitionId": "review"}, nil)
	bob.must("GET", "/api/issues/"+bug.Key, nil, &view)
	if view.Issue.StatusID != review.ID || view.Issue.AssigneeID != ids["amy"] {
		t.Fatalf("後置動作：%+v", view)
	}

	// 子任務未完成 → 不能結案
	sub := amy.create(types["Sub-task"], map[string]any{"summary": "子", "parentId": bug.ID})
	amy.expect(400, "subtasks_open", "POST", "/api/issues/"+bug.Key+"/transitions", map[string]any{"transitionId": "close", "fields": map[string]any{"resolutionId": 2}})
	amy.expect(400, "required", "POST", "/api/issues/"+bug.Key+"/transitions", map[string]any{"transitionId": "close"})
	amy.expect(400, "unknown_field", "POST", "/api/issues/"+bug.Key+"/transitions", map[string]any{"transitionId": "close", "fields": map[string]any{"summary": "x"}})
	amy.must("POST", "/api/issues/"+sub.Key+"/transitions", map[string]any{"transitionId": "done"}, nil)

	// 移除使用中的狀態：必須指定遷移目標
	def = map[string]any{"statuses": []int64{1, 3}, "initial": 1, "transitions": []map[string]any{{"id": "done", "name": "完成", "from": []int64{1}, "to": 3}}}
	admin.must("PUT", path+"/draft", def, nil)
	admin.expect(409, "migration_required", "POST", path+"/publish", map[string]any{})
	if got := amy.transitions(bug.Key); len(got) != 1 || got[0] != "close" {
		t.Fatal("發布失敗時應維持原流程", got)
	}
	admin.must("POST", path+"/publish", map[string]any{"mapping": map[string]int64{itoa(review.ID): 1}}, nil)
	bob.must("GET", "/api/issues/"+bug.Key, nil, &view)
	if view.Issue.StatusID != 1 {
		t.Fatal("應遷移到待辦", view.Issue.StatusID)
	}

	// 未確認的重建項目不可啟用
	admin.must("PUT", path+"/draft", map[string]any{"statuses": []int64{1, 3}, "initial": 1, "unverifiedStatuses": []int64{3},
		"transitions": []map[string]any{{"id": "done", "name": "完成", "from": []int64{1}, "to": 3, "unverified": true}}}, nil)
	admin.expect(409, "workflow_unverified", "POST", path+"/publish", map[string]any{})
	admin.expect(400, "invalid_workflow", "PUT", path+"/draft", map[string]any{"statuses": []int64{1}, "initial": 3})
}
