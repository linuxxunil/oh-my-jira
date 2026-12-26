package api_test

import (
	"slices"
	"strings"
	"testing"
)

type forestView struct {
	Structure struct{ Level string }
	Forest    struct {
		Rows []struct {
			ID, Kind, Title, ParentID, Relation string
			NodeID                              *int64
			Depth                               int
			Issue                               *struct{ Key, Summary string }
			Totals                              *struct{ Count, Done, RemainingEstimate int }
		}
		Warnings []struct{ Code string }
	}
}

// outline 把樹畫成縮排文字，方便比對。
func (c *client) outline(id int64) string {
	c.e.t.Helper()
	var v forestView
	c.must("GET", "/api/structures/"+itoa(id), nil, &v)
	var lines []string
	for _, r := range v.Forest.Rows {
		name := r.Title
		if r.Issue != nil {
			name = r.Issue.Summary
		}
		lines = append(lines, strings.Repeat("-", r.Depth)+name)
	}
	return strings.Join(lines, " ")
}

func (c *client) row(id int64, name string) string {
	c.e.t.Helper()
	var v forestView
	c.must("GET", "/api/structures/"+itoa(id), nil, &v)
	for _, r := range v.Forest.Rows {
		if r.Title == name || (r.Issue != nil && r.Issue.Summary == name) {
			return r.ID
		}
	}
	c.e.t.Fatalf("找不到 %s", name)
	return ""
}

func TestStructureManual(t *testing.T) {
	e := newEnv(t)
	amy, bob, types, ids := project(e)
	a := amy.create(types["Task"], map[string]any{"summary": "甲", "remainingEstimate": 60})
	amy.create(types["Task"], map[string]any{"summary": "乙", "remainingEstimate": 30})
	var one, two, folder, node struct{ ID int64 }
	amy.must("POST", "/api/structures", map[string]any{"name": "路線圖"}, &one)
	amy.must("POST", "/api/structures", map[string]any{"name": "另一棵"}, &two)
	base := "/api/structures/" + itoa(one.ID)
	amy.must("POST", base+"/nodes", map[string]any{"kind": "folder", "title": "資料夾"}, &folder)
	amy.must("POST", base+"/nodes", map[string]any{"kind": "issue", "issueKey": a.Key, "parentId": folder.ID}, &node)
	amy.must("POST", base+"/nodes", map[string]any{"kind": "issue", "issueKey": "ABC-L2"}, nil)
	amy.must("POST", "/api/structures/"+itoa(two.ID)+"/nodes", map[string]any{"kind": "issue", "issueKey": a.Key}, nil)

	check := func(want string) {
		t.Helper()
		if got := amy.outline(one.ID); got != want {
			t.Fatalf("樹：%q，期望 %q", got, want)
		}
	}
	check("資料夾 -甲 乙")
	move := func(src, dst, zone string) map[string]any {
		return map[string]any{"rowId": amy.row(one.ID, src), "targetId": amy.row(one.ID, dst), "zone": zone}
	}
	// 子樹一起移動，且不影響另一棵樹
	amy.must("POST", base+"/move", move("資料夾", "乙", "after"), nil)
	check("乙 資料夾 -甲")
	amy.must("POST", base+"/move", move("乙", "甲", "inside"), nil)
	check("資料夾 -甲 --乙")
	var v forestView
	amy.must("GET", base, nil, &v)
	if got := v.Forest.Rows[0].Totals; got.Count != 2 || got.RemainingEstimate != 90 {
		t.Fatalf("彙總：%+v", got)
	}
	if got := amy.outline(two.ID); got != "甲" {
		t.Fatal("另一棵樹被影響", got)
	}
	amy.expect(400, "hierarchy_cycle", "POST", base+"/move", move("資料夾", "乙", "inside"))
	amy.must("POST", base+"/move", move("乙", "資料夾", "before"), nil)
	check("乙 資料夾 -甲")

	// 移除子樹後復原
	amy.must("DELETE", base+"/nodes/"+itoa(folder.ID), nil, nil)
	check("乙")
	amy.must("POST", base+"/undo", nil, nil)
	check("乙 資料夾 -甲")
	amy.must("POST", base+"/undo", nil, nil) // 復原前一次移動
	check("資料夾 -甲 --乙")

	// 權限：沒有授權看不到；檢視者不能改；編輯者可以
	bob.expect(404, "not_found", "GET", base, nil)
	amy.must("PUT", base, map[string]any{"name": "路線圖", "grants": []map[string]any{{"userId": ids["bob"], "level": "view"}}}, nil)
	if got := bob.outline(one.ID); got != "資料夾 -甲 --乙" {
		t.Fatal(got)
	}
	bob.expect(403, "forbidden", "POST", base+"/undo", nil)
	bob.expect(403, "forbidden", "PUT", base, map[string]any{"name": "x"})
	amy.must("PUT", base, map[string]any{"name": "路線圖", "everyoneLevel": "edit"}, nil)
	bob.must("POST", base+"/nodes", map[string]any{"kind": "folder", "title": "鮑伯"}, nil)

	// 無權瀏覽專案的人看不到 issue
	admin := e.admin()
	admin.must("POST", "/api/projects", map[string]any{"key": "SEC", "name": "機密"}, nil)
	var cfg struct{ Types []struct{ ID int64 } }
	admin.must("GET", "/api/projects/SEC/config", nil, &cfg)
	var secret issueJSON
	admin.must("POST", "/api/issues", map[string]any{"projectKey": "SEC", "typeId": cfg.Types[2].ID, "fields": map[string]any{"summary": "秘密"}}, &secret)
	admin.must("POST", base+"/nodes", map[string]any{"kind": "issue", "issueKey": secret.Key}, nil)
	if got := amy.outline(one.ID); strings.Contains(got, "秘密") {
		t.Fatal("洩漏", got)
	}
	amy.expect(404, "not_found", "POST", base+"/nodes", map[string]any{"kind": "issue", "issueKey": secret.Key})
	var history []struct{ Op, Summary string }
	amy.must("GET", base+"/history", nil, &history)
	if slices.ContainsFunc(history, func(h struct{ Op, Summary string }) bool { return strings.HasPrefix(h.Summary, "SEC-") }) {
		t.Fatal("歷史洩漏編號", history)
	}
}

func TestStructureGenerators(t *testing.T) {
	e := withSearch(t)
	amy, _, types, _ := project(e)
	epic1 := amy.create(types["Epic"], map[string]any{"summary": "史詩一", "labels": []string{"root"}})
	amy.create(types["Epic"], map[string]any{"summary": "史詩二", "labels": []string{"root"}})
	story := amy.create(types["Story"], map[string]any{"summary": "故事", "epicId": epic1.ID, "priorityId": 1})
	amy.create(types["Story"], map[string]any{"summary": "另一故事", "epicId": epic1.ID, "priorityId": 4})
	e.index()
	var st struct{ ID int64 }
	amy.must("POST", "/api/structures", map[string]any{"name": "版本規劃"}, &st)
	base := "/api/structures/" + itoa(st.ID)
	var insert, extend, filter, sorting, group struct{ ID int64 }
	amy.must("POST", base+"/nodes", map[string]any{"kind": "insert", "config": map[string]any{"jql": "labels = root ORDER BY key"}}, &insert)
	amy.must("POST", base+"/nodes", map[string]any{"kind": "extend", "config": map[string]any{"relations": []string{"epic", "subtask"}}}, &extend)
	check := func(want string) {
		t.Helper()
		if got := amy.outline(st.ID); got != want {
			t.Fatalf("樹：%q，期望 %q", got, want)
		}
	}
	check("史詩一 -故事 -另一故事 史詩二")

	// 新增子任務後自動出現
	amy.create(types["Sub-task"], map[string]any{"summary": "子工作", "parentId": story.ID})
	check("史詩一 -故事 --子工作 -另一故事 史詩二")

	// 在 extend 產生的列上拖放，改的是原生關係
	amy.must("POST", base+"/move", map[string]any{"rowId": amy.row(st.ID, "故事"), "targetId": amy.row(st.ID, "史詩二"), "zone": "inside"}, nil)
	check("史詩一 -另一故事 史詩二 -故事 --子工作")
	var view struct{ Issue struct{ EpicID *int64 } }
	amy.must("GET", "/api/issues/"+story.Key, nil, &view)
	if view.Issue.EpicID == nil || *view.Issue.EpicID == epic1.ID {
		t.Fatal("Epic Link 未更新")
	}
	amy.expect(400, "invalid_parent", "POST", base+"/move", map[string]any{"rowId": amy.row(st.ID, "故事"), "targetId": amy.row(st.ID, "另一故事"), "zone": "inside"})
	amy.expect(400, "structure_move_generated", "POST", base+"/move", map[string]any{"rowId": amy.row(st.ID, "史詩一"), "targetId": "", "zone": "inside"})

	// 排序、過濾、分組
	amy.must("POST", base+"/nodes", map[string]any{"kind": "sort", "config": map[string]any{"field": "key", "desc": true}}, &sorting)
	check("史詩二 -故事 --子工作 史詩一 -另一故事")
	amy.must("DELETE", base+"/nodes/"+itoa(sorting.ID), nil, nil)
	e.index()
	amy.must("POST", base+"/nodes", map[string]any{"kind": "filter", "config": map[string]any{"jql": `summary ~ "子工作"`}}, &filter)
	check("史詩二 -故事 --子工作") // 保留符合者的祖先
	amy.must("DELETE", base+"/nodes/"+itoa(filter.ID), nil, nil)
	amy.must("POST", base+"/nodes", map[string]any{"kind": "group", "config": map[string]any{"field": "type"}}, &group)
	check("Epic -史詩一 --另一故事 -史詩二 --故事 ---子工作")
	amy.must("DELETE", base+"/nodes/"+itoa(group.ID), nil, nil)

	// issue link 作為父子關係，且不形成循環
	amy.must("DELETE", base+"/nodes/"+itoa(extend.ID), nil, nil)
	amy.must("DELETE", base+"/nodes/"+itoa(insert.ID), nil, nil)
	amy.must("POST", base+"/nodes", map[string]any{"kind": "issue", "issueKey": epic1.Key}, nil)
	amy.must("POST", base+"/nodes", map[string]any{"kind": "extend", "config": map[string]any{"relations": []string{"link:1"}}}, nil)
	link := func(from, to string) {
		amy.must("POST", "/api/issues/"+from+"/links", map[string]any{"typeId": 1, "targetKey": to, "outward": true}, nil)
	}
	link(epic1.Key, story.Key)
	link(epic1.Key, "ABC-L4")
	link(story.Key, epic1.Key) // 資料上的循環不可讓展開無窮遞迴
	check("史詩一 -故事 -另一故事")
	amy.must("POST", base+"/move", map[string]any{"rowId": amy.row(st.ID, "另一故事"), "targetId": amy.row(st.ID, "故事"), "zone": "inside"}, nil)
	check("史詩一 -故事 --另一故事")

	// 搜尋中斷時明確警告
	good := e.search.URL
	e.search.URL = "http://127.0.0.1:1"
	amy.must("POST", base+"/nodes", map[string]any{"kind": "insert", "config": map[string]any{"jql": "labels = root"}}, nil)
	var v forestView
	amy.must("GET", base, nil, &v)
	e.search.URL = good
	if len(v.Forest.Warnings) != 1 || v.Forest.Warnings[0].Code != "search_unavailable" {
		t.Fatal(v.Forest.Warnings)
	}
}

func TestNativeHierarchy(t *testing.T) {
	e := newEnv(t)
	amy, _, types, _ := project(e)
	epic := amy.create(types["Epic"], map[string]any{"summary": "史詩"})
	story := amy.create(types["Story"], map[string]any{"summary": "故事", "epicId": epic.ID})
	sub := amy.create(types["Sub-task"], map[string]any{"summary": "子工作", "parentId": story.ID})
	top := amy.create(types["Task"], map[string]any{"summary": "上層"})
	set := func(key, field string, v any) map[string]any {
		return map[string]any{"changes": map[string]any{field: v}}
	}
	amy.must("PATCH", "/api/issues/"+epic.Key, set(epic.Key, "parentLinkId", top.ID), nil)

	var view struct {
		Parents, Children []struct{ Key, Relation string }
	}
	amy.must("GET", "/api/issues/"+epic.Key, nil, &view)
	if len(view.Parents) != 1 || view.Parents[0].Relation != "parentLink" || len(view.Children) != 1 || view.Children[0].Key != story.Key {
		t.Fatalf("%+v", view)
	}
	// 跨三種關係的循環
	amy.expect(400, "hierarchy_cycle", "PATCH", "/api/issues/"+top.Key, set(top.Key, "parentLinkId", sub.ID))
	amy.expect(400, "hierarchy_cycle", "PATCH", "/api/issues/"+story.Key, set(story.Key, "parentLinkId", sub.ID))
	amy.expect(400, "hierarchy_cycle", "PATCH", "/api/issues/"+epic.Key, set(epic.Key, "parentLinkId", epic.ID))

	var picked []struct{ Key string }
	amy.must("GET", "/api/issue-picker?q=史&kind=epic", nil, &picked)
	if len(picked) != 1 || picked[0].Key != epic.Key {
		t.Fatal(picked)
	}
}

func TestStructureTotalsCountOnce(t *testing.T) {
	e := newEnv(t)
	amy, _, types, _ := project(e)
	epic := amy.create(types["Epic"], map[string]any{"summary": "史詩"})
	story := amy.create(types["Story"], map[string]any{"summary": "故事", "epicId": epic.ID, "remainingEstimate": 3600, "duedate": "2027-02-01"})
	var st, folder struct{ ID int64 }
	amy.must("POST", "/api/structures", map[string]any{"name": "彙總"}, &st)
	base := "/api/structures/" + itoa(st.ID)
	amy.must("POST", base+"/nodes", map[string]any{"kind": "folder", "title": "全部"}, &folder)
	// 同一張故事在資料夾下出現兩次：手動放一次、由史詩展開一次
	for _, key := range []string{epic.Key, story.Key} {
		amy.must("POST", base+"/nodes", map[string]any{"kind": "issue", "issueKey": key, "parentId": folder.ID}, nil)
	}
	amy.must("POST", base+"/nodes", map[string]any{"kind": "extend", "config": map[string]any{"relations": []string{"epic"}}}, nil)
	var v forestView
	amy.must("GET", base, nil, &v)
	if len(v.Forest.Rows) != 4 {
		t.Fatal(amy.outline(st.ID))
	}
	if got := v.Forest.Rows[0].Totals; got.Count != 2 || got.RemainingEstimate != 3600 {
		t.Fatalf("同一 issue 應只計一次：%+v", got)
	}
}
