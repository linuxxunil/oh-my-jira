// devhq 是示範用的模擬總部，資料全部虛構。只給本機開發環境使用。
package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"github.com/linuxxunil/oh-my-jira/internal/hq/hqtest"
)

type m = hqtest.M

func main() {
	if os.Getenv("OHJ_ENV") != "dev" {
		log.Fatal("devhq 只能在 OHJ_ENV=dev 執行")
	}
	listen, base := os.Getenv("DEVHQ_LISTEN"), os.Getenv("DEVHQ_URL")
	if listen == "" {
		listen = "127.0.0.1:18090"
	}
	if base == "" {
		base = "http://127.0.0.1:18090"
	}
	server := &http.Server{Addr: listen, Handler: withChange(demo(base)), ReadHeaderTimeout: 5 * time.Second}
	log.Printf("模擬總部 %s（權杖 %s）", base, hqtest.Token)
	log.Fatal(server.ListenAndServe())
}

// withChange 加上 /demo/change：模擬「總部有人改了 HQD-2」，用來試合併與衝突解決。
func withChange(s *hqtest.Server) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /demo/change", func(w http.ResponseWriter, _ *http.Request) {
		s.Lock()
		defer s.Unlock()
		story := s.Issues["HQD-2"]
		story.Fields["summary"] = "支援單一登入（總部改的標題）"
		story.Fields["priority"] = s.Priorities[1]
		story.Fields["updated"] = time.Now().Format("2006-01-02T15:04:05.000-0700")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("已修改模擬總部的 HQD-2（摘要與優先序）。回到系統按「合併總部變更」。\n"))
	})
	mux.Handle("/", s.Config.Handler)
	return mux
}

func demo(base string) *hqtest.Server {
	s := hqtest.New()
	const when = "2026-03-02T10:00:00.000+0800"
	amy, lin := m{"name": "amy", "displayName": "Amy"}, m{"name": "hq.lin", "displayName": "總部 林"}
	status := func(id, name, category string) m {
		return m{"id": id, "name": name, "statusCategory": m{"key": category}}
	}
	open, review, closed := status("10", "Open", "new"), status("20", "In Review", "indeterminate"), status("30", "Closed", "done")
	types := []m{{"id": "1", "name": "Epic"}, {"id": "2", "name": "Story"}, {"id": "3", "name": "Sub-task", "subtask": true}}
	s.Statuses = []m{open, review, closed}
	s.Priorities = []m{{"id": "1", "name": "High"}, {"id": "2", "name": "Medium"}}
	s.Resolutions = []m{{"id": "1", "name": "Done"}}
	s.LinkTypes = []m{{"id": "1", "name": "Blocks", "inward": "is blocked by", "outward": "blocks"}}
	s.Fields = []m{
		{"id": "customfield_1", "name": "Epic Link", "custom": true, "schema": m{"custom": "com.pyxis.greenhopper.jira:gh-epic-link"}},
		{"id": "customfield_2", "name": "客戶", "custom": true, "schema": m{"custom": "demo:select"}},
	}
	s.Projects["HQD"] = m{"id": "100", "key": "HQD", "name": "模擬總部專案", "lead": lin, "issueTypes": types,
		"components": []m{{"id": "1", "name": "後端"}}, "versions": []m{{"id": "1", "name": "1.0"}}}
	s.TypeStatuses = map[string][]m{"HQD": {}}
	for _, t := range types {
		s.TypeStatuses["HQD"] = append(s.TypeStatuses["HQD"], m{"id": t["id"], "name": t["name"], "statuses": []m{open, review, closed}})
	}
	s.Transitions = map[string][]m{
		"10": {{"id": "11", "name": "送審", "to": review}},
		"20": {{"id": "21", "name": "結案", "to": closed, "fields": m{"resolution": m{"required": true}}}, {"id": "22", "name": "退回", "to": open}},
		"30": {{"id": "31", "name": "重新開啟", "to": open}},
	}
	issue := func(id, key string, typ int, summary string, st m, extra m) *hqtest.Issue {
		fields := m{"summary": summary, "project": m{"id": "100", "key": "HQD"}, "issuetype": types[typ], "status": st,
			"priority": s.Priorities[1], "reporter": lin, "creator": lin, "created": when, "updated": when}
		for k, v := range extra {
			fields[k] = v
		}
		i := &hqtest.Issue{ID: id, Key: key, Fields: fields}
		s.Issues[key] = i
		return i
	}
	issue("1001", "HQD-1", 0, "登入改版", open, nil)
	story := issue("1002", "HQD-2", 1, "支援單一登入", review, m{
		"description": "h2. 目標\n* 使用公司帳號登入\n* {{session}} 8 小時", "assignee": amy, "priority": s.Priorities[0],
		"labels": []string{"auth"}, "components": []m{{"id": "1", "name": "後端"}}, "fixVersions": []m{{"id": "1", "name": "1.0"}},
		"customfield_1": "HQD-1", "customfield_2": m{"value": "甲公司"},
		"attachment": []m{{"id": "500", "filename": "會議記錄.txt", "author": lin, "created": when, "size": 12,
			"content": base + "/secure/attachment/500"}},
	})
	s.Files["500"] = "示範附件"
	comment := func(id, body string) m {
		return m{"id": id, "author": lin, "body": body, "created": when, "updated": when}
	}
	secret := comment("3", "限定角色的留言，不應匯入")
	secret["visibility"] = m{"type": "role", "value": "Developers"}
	story.Comments = []m{comment("1", "規格已確認。"), comment("2", "請 [~amy] 評估時程。"), secret}
	story.Histories = []m{{"id": "1", "author": amy, "created": when, "items": []m{{"field": "status", "fromString": "Open", "toString": "In Review"}}}}
	issue("1003", "HQD-3", 2, "寫登入頁", open, m{"parent": m{"key": "HQD-2"}, "assignee": amy})
	issue("1004", "HQD-4", 1, "受限議題（不應匯入）", open, m{"security": m{"name": "內部"}})
	issue("1005", "HQD-5", 1, "密碼政策", closed, m{"resolution": s.Resolutions[0], "resolutiondate": when, "customfield_1": "HQD-1",
		"issuelinks": []m{{"id": "900", "type": s.LinkTypes[0], "outwardIssue": m{"key": "HQD-2"}}}})
	columns := []m{{"name": "待辦", "statuses": []m{{"id": "10"}}}, {"name": "審查", "statuses": []m{{"id": "20"}}, "max": 3},
		{"name": "完成", "statuses": []m{{"id": "30"}}}}
	s.Boards = []m{{"id": 1, "name": "總部 Scrum", "type": "scrum", "project": "HQD", "filter": "1", "columns": columns,
		"sprints": []m{{"id": 1, "name": "Sprint 1", "state": "active", "originBoardId": 1, "startDate": when, "endDate": "2026-03-16T10:00:00.000+0800"}},
		"issues":  []string{"HQD-2", "HQD-3", "HQD-5", "HQD-1"}}}
	s.Filters = map[string]string{"1": "project = HQD ORDER BY Rank"}
	s.Sprint = map[string][]string{"1": {"HQD-2", "HQD-3"}}
	return s
}
