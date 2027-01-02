package api_test

import (
	"slices"
	"testing"
)

type cardList []struct {
	Key      string
	StatusID int64
}

func (l cardList) keys() []string {
	out := []string{}
	for _, c := range l {
		out = append(out, c.Key)
	}
	return out
}

type backlogView struct {
	Sprints []struct {
		Sprint struct {
			ID    int64
			State string
		}
		Cards cardList
	}
	Cards cardList
}

func TestBoardAndSprints(t *testing.T) {
	e := withSearch(t)
	amy, bob, types, _ := project(e)
	admin := e.admin()
	var keys []string
	for _, summary := range []string{"一", "二", "三"} {
		keys = append(keys, amy.create(types["Task"], map[string]any{"summary": summary}).Key)
	}
	e.index()
	var board struct{ ID int64 }
	amy.expect(403, "forbidden", "POST", "/api/boards", map[string]any{"name": "衝刺看板", "type": "scrum", "projectKey": "ABC"})
	admin.must("POST", "/api/boards", map[string]any{"name": "衝刺看板", "type": "scrum", "projectKey": "ABC"}, &board)
	base := "/api/boards/" + itoa(board.ID)
	backlog := func() backlogView {
		t.Helper()
		var v backlogView
		amy.must("GET", base+"/backlog", nil, &v)
		return v
	}
	expect := func(got cardList, want ...string) {
		t.Helper()
		if !slices.Equal(got.keys(), append([]string{}, want...)) {
			t.Fatalf("%v，期望 %v", got.keys(), want)
		}
	}
	expect(backlog().Cards, keys[0], keys[1], keys[2])

	// backlog 排序
	amy.must("PUT", "/api/issues/"+keys[2]+"/schedule", map[string]any{"beforeKey": keys[0]}, nil)
	expect(backlog().Cards, keys[2], keys[0], keys[1])
	amy.must("PUT", "/api/issues/"+keys[2]+"/schedule", map[string]any{"afterKey": keys[0]}, nil)
	expect(backlog().Cards, keys[0], keys[2], keys[1])
	for range 30 { // 一再插入同一位置仍維持順序
		amy.must("PUT", "/api/issues/"+keys[1]+"/schedule", map[string]any{"beforeKey": keys[2]}, nil)
		amy.must("PUT", "/api/issues/"+keys[2]+"/schedule", map[string]any{"beforeKey": keys[1]}, nil)
	}
	expect(backlog().Cards, keys[0], keys[2], keys[1])

	// 建立、開始
	var s1, s2 struct{ ID int64 }
	amy.expect(403, "forbidden", "POST", base+"/sprints", map[string]any{})
	admin.must("POST", base+"/sprints", map[string]any{}, &s1)
	admin.must("POST", base+"/sprints", map[string]any{"name": "下一輪"}, &s2)
	for _, k := range keys {
		amy.must("PUT", "/api/issues/"+k+"/schedule", map[string]any{"sprint": s1.ID}, nil)
	}
	if v := backlog(); len(v.Cards) != 0 || len(v.Sprints) != 2 || len(v.Sprints[0].Cards) != 3 {
		t.Fatalf("%+v", v)
	}
	var view struct {
		Sprint *struct{ ID int64 }
		Cards  cardList
	}
	amy.must("GET", base, nil, &view)
	if view.Sprint != nil {
		t.Fatal("尚未開始不應顯示")
	}
	admin.expect(400, "sprint_dates", "POST", "/api/sprints/"+itoa(s1.ID)+"/start", map[string]any{})
	start := map[string]any{"endAt": "2030-01-14T00:00:00Z"}
	admin.must("POST", "/api/sprints/"+itoa(s1.ID)+"/start", start, nil)
	admin.expect(400, "sprint_already_active", "POST", "/api/sprints/"+itoa(s2.ID)+"/start", start)
	e.index()
	amy.must("GET", base, nil, &view)
	expect(view.Cards, keys[0], keys[2], keys[1])
	if got := amy.search(`sprint in openSprints() AND sprint = ` + itoa(s1.ID)); len(got) != 3 {
		t.Fatal(got)
	}

	// 完成一張後結束 sprint：未完成的必須指定去向
	amy.must("POST", "/api/issues/"+keys[0]+"/transitions", map[string]any{"transitionId": "done", "fields": map[string]any{}}, nil)
	admin.expect(409, "sprint_unfinished", "POST", "/api/sprints/"+itoa(s1.ID)+"/complete", map[string]any{})
	admin.must("POST", "/api/sprints/"+itoa(s1.ID)+"/complete", map[string]any{"moveTo": s2.ID}, nil)
	v := backlog()
	if len(v.Sprints) != 1 {
		t.Fatalf("%+v", v)
	}
	expect(v.Sprints[0].Cards, keys[2], keys[1])
	expect(v.Cards) // 已完成者不回 backlog
	admin.must("POST", "/api/sprints/"+itoa(s2.ID)+"/start", start, nil)
	admin.must("POST", "/api/sprints/"+itoa(s2.ID)+"/complete", map[string]any{"moveTo": "backlog"}, nil)
	expect(backlog().Cards, keys[2], keys[1])
	amy.expect(400, "invalid_value", "PUT", "/api/issues/"+keys[1]+"/schedule", map[string]any{"sprint": s1.ID})
	var history []struct {
		Items []struct{ Field, ToText string }
	}
	amy.must("GET", "/api/issues/"+keys[1]+"/history", nil, &history)
	moves := 0
	for _, h := range history {
		for _, i := range h.Items {
			if i.Field == "sprint" {
				moves++
			}
		}
	}
	if moves != 3 {
		t.Fatal("歷史應記錄三次 sprint 變更", moves)
	}

	// Kanban：依狀態分欄，欄位設定與 WIP
	var kanban struct{ ID int64 }
	admin.must("POST", "/api/boards", map[string]any{"name": "流動", "type": "kanban", "projectKey": "ABC"}, &kanban)
	var k struct {
		Board struct {
			Columns []struct {
				Name      string
				StatusIds []int64
				WipLimit  int
			}
		}
		Cards cardList
	}
	amy.must("GET", "/api/boards/"+itoa(kanban.ID), nil, &k)
	if len(k.Cards) != 3 || len(k.Board.Columns) != 3 {
		t.Fatalf("%+v", k)
	}
	columns := []map[string]any{{"name": "做", "statusIds": []int64{1, 2}, "wipLimit": 1}, {"name": "好", "statusIds": []int64{2}}}
	admin.expect(400, "status_in_two_columns", "PUT", "/api/boards/"+itoa(kanban.ID), map[string]any{"name": "流動", "columns": columns})
	columns[1]["statusIds"] = []int64{3}
	admin.must("PUT", "/api/boards/"+itoa(kanban.ID), map[string]any{"name": "流動", "columns": columns}, nil)
	bob.must("GET", "/api/boards/"+itoa(kanban.ID), nil, &k)
	if k.Board.Columns[0].WipLimit != 1 {
		t.Fatal(k.Board.Columns)
	}
}

func TestVersionRelease(t *testing.T) {
	e := newEnv(t)
	amy, _, types, _ := project(e)
	admin := e.admin()
	var v1, v2 struct{ ID int64 }
	admin.must("POST", "/api/projects/ABC/versions", map[string]any{"name": "1.0"}, &v1)
	admin.must("POST", "/api/projects/ABC/versions", map[string]any{"name": "1.1"}, &v2)
	done := amy.create(types["Task"], map[string]any{"summary": "完成的", "fixVersionIds": []int64{v1.ID}})
	open := amy.create(types["Task"], map[string]any{"summary": "沒完成", "fixVersionIds": []int64{v1.ID}})
	amy.must("POST", "/api/issues/"+done.Key+"/transitions", map[string]any{"transitionId": "done", "fields": map[string]any{}}, nil)
	progress := func() []struct {
		ID          int64
		Released    bool
		Total, Done int
		ReleaseDate *string
	} {
		var list []struct {
			ID          int64
			Released    bool
			Total, Done int
			ReleaseDate *string
		}
		amy.must("GET", "/api/projects/ABC/version-progress", nil, &list)
		return list
	}
	if p := progress(); p[0].Total != 2 || p[0].Done != 1 {
		t.Fatalf("%+v", p)
	}
	release := "/api/projects/ABC/versions/" + itoa(v1.ID) + "/release"
	amy.expect(403, "forbidden", "POST", release, map[string]any{})
	admin.expect(409, "version_unfinished", "POST", release, map[string]any{})
	admin.must("POST", release, map[string]any{"moveTo": v2.ID, "releaseDate": "2027-03-01"}, nil)
	p := progress()
	if !p[0].Released || p[0].Total != 1 || p[1].Total != 1 || *p[0].ReleaseDate != "2027-03-01" {
		t.Fatalf("%+v", p)
	}
	var view struct {
		Issue struct{ FixVersionIds []int64 }
	}
	amy.must("GET", "/api/issues/"+open.Key, nil, &view)
	if !slices.Equal(view.Issue.FixVersionIds, []int64{v2.ID}) {
		t.Fatal(view.Issue.FixVersionIds)
	}
	admin.must("PUT", "/api/projects/ABC/versions/"+itoa(v1.ID), map[string]any{"name": "1.0", "released": true, "archived": true}, nil)
}

func TestBurndownSwimlanesQuickFilters(t *testing.T) {
	e := withSearch(t)
	amy, _, types, ids := project(e)
	admin := e.admin()
	var board, sprint struct{ ID int64 }
	admin.must("POST", "/api/boards", map[string]any{"name": "板", "type": "scrum", "projectKey": "ABC"}, &board)
	base := "/api/boards/" + itoa(board.ID)
	admin.must("POST", base+"/sprints", map[string]any{}, &sprint)
	epic := amy.create(types["Epic"], map[string]any{"summary": "史詩一"})
	a := amy.create(types["Story"], map[string]any{"summary": "甲", "originalEstimate": 7200, "epicId": epic.ID, "assigneeId": ids["amy"]})
	b := amy.create(types["Story"], map[string]any{"summary": "乙", "originalEstimate": 3600})
	c := amy.create(types["Story"], map[string]any{"summary": "中途加入", "originalEstimate": 1800})
	add := func(key string) {
		amy.must("PUT", "/api/issues/"+key+"/schedule", map[string]any{"sprint": sprint.ID}, nil)
	}
	add(a.Key)
	add(b.Key)
	admin.must("POST", "/api/sprints/"+itoa(sprint.ID)+"/start", map[string]any{"endAt": "2030-01-14T00:00:00Z"}, nil)

	type burndown struct {
		Points []struct {
			Remaining, Open int
		}
	}
	read := func() [][2]int {
		var v burndown
		amy.must("GET", "/api/sprints/"+itoa(sprint.ID)+"/burndown", nil, &v)
		out := [][2]int{}
		for _, p := range v.Points {
			out = append(out, [2]int{p.Remaining, p.Open})
		}
		return out
	}
	transition := func(key, id string) {
		amy.must("POST", "/api/issues/"+key+"/transitions", map[string]any{"transitionId": id, "fields": map[string]any{}}, nil)
	}
	expect := func(want ...[2]int) {
		t.Helper()
		if got := read(); !slices.Equal(got, want) {
			t.Fatalf("%v，期望 %v", got, want)
		}
	}
	expect([2]int{10800, 2})
	transition(a.Key, "done")
	expect([2]int{10800, 2}, [2]int{3600, 1})
	// 重新開啟、改估計、中途加入：各自在發生時反映，不改寫更早的點
	var view struct {
		Transitions []struct {
			ID string
			To int64
		}
	}
	amy.must("GET", "/api/issues/"+a.Key, nil, &view)
	reopened := false
	for _, tr := range view.Transitions {
		if tr.To == 1 {
			transition(a.Key, tr.ID)
			reopened = true
			break
		}
	}
	if !reopened {
		t.Fatalf("沒有重新開啟的轉換：%+v", view.Transitions)
	}
	amy.must("PATCH", "/api/issues/"+b.Key, map[string]any{"changes": map[string]any{"remainingEstimate": 1200}}, nil)
	add(c.Key)
	amy.must("POST", "/api/issues/"+b.Key+"/worklogs", map[string]any{"timeSpent": "10m"}, nil)
	expect([2]int{10800, 2}, [2]int{3600, 1}, [2]int{10800, 2}, [2]int{8400, 2}, [2]int{10200, 3}, [2]int{9600, 3})

	// 泳道資料與快速篩選
	settings := map[string]any{"name": "板", "swimlane": "epic", "quickFilters": []map[string]any{{"name": "我的", "jql": "assignee = currentUser()"}},
		"columns": []map[string]any{{"name": "做", "statusIds": []int64{1, 2, 3}}}}
	admin.must("PUT", base, settings, nil)
	e.index()
	var v struct {
		Cards []struct {
			Key      string
			EpicName *string
		}
	}
	amy.must("GET", base, nil, &v)
	if len(v.Cards) != 3 || v.Cards[0].EpicName == nil || *v.Cards[0].EpicName != "史詩一" {
		t.Fatalf("%+v", v)
	}
	amy.must("GET", base+"?quick=0", nil, &v)
	if len(v.Cards) != 1 || v.Cards[0].Key != a.Key {
		t.Fatalf("%+v", v)
	}
	settings["quickFilters"] = []map[string]any{{"name": "壞", "jql": "nope = 1 AND"}}
	admin.expect(400, "jql_syntax", "PUT", base, settings)

	// 結束後不再受 issue 移出影響
	admin.must("POST", "/api/sprints/"+itoa(sprint.ID)+"/complete", map[string]any{"moveTo": "backlog"}, nil)
	if got := read(); got[len(got)-1] != [2]int{9600, 3} {
		t.Fatal(got)
	}
}
