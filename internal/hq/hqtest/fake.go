// Package hqtest 是模擬總部。行為依 Jira Server 9.12 公開文件，尚未依實測報告校正。
package hqtest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const Token = "hq-token-for-tests"

type M = map[string]any

// Server 的內容可在測試中直接修改；修改時先 Lock。
type Server struct {
	*httptest.Server
	sync.Mutex

	Projects map[string]M
	// Issues 依 key；fields 內的 comment、worklog 為陣列。
	Issues      map[string]*Issue
	Fields      []M
	Statuses    []M
	Priorities  []M
	Resolutions []M
	LinkTypes   []M
	// TypeStatuses 依專案代碼；Transitions 依目前狀態 ID
	TypeStatuses map[string][]M
	Transitions  map[string][]M
	// Boards 的欄位：id、name、type、project、filter、columns、sprints、issues
	Boards  []M
	Filters map[string]string // filter ID → JQL
	Sprint  map[string][]string
	Files   map[string]string // 附件 ID → 內容
	// Fail 讓指定路徑回傳該狀態碼。
	Fail map[string]int
	// PageSize 是單頁上限（模擬總部縮小分頁）。
	PageSize int
	Requests []string
	// Writable 開啟後接受建立、修改、留言與轉換。
	Writable bool
	// Lose 讓符合「方法 路徑」的寫入照常生效但回應 500（模擬回應遺失）。
	Lose map[string]bool
	// ReadOnlyFields 出現在修改請求時整筆回 400。
	ReadOnlyFields map[string]bool
	created        int
}

type Issue struct {
	ID          string
	Key         string
	Fields      M
	Comments    []M
	Worklogs    []M
	Histories   []M
	RemoteLinks []M
	// InScope 為 false 時不出現在搜尋結果（模擬範圍外的 issue）。
	OutOfScope bool
}

func New() *Server {
	s := &Server{Projects: map[string]M{}, Issues: map[string]*Issue{}, Files: map[string]string{}, Fail: map[string]int{}, PageSize: 50}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

var (
	keyList   = regexp.MustCompile(`project in \(([^)]*)\)`)
	issueKeys = regexp.MustCompile(`key in \(([^)]*)\)`)
)

func list(raw string) []string {
	var out []string
	for _, p := range strings.Split(raw, ",") {
		out = append(out, strings.Trim(p, ` "`))
	}
	return out
}

func page(items []M, r *http.Request, size int) ([]M, int) {
	start, _ := strconv.Atoi(r.URL.Query().Get("startAt"))
	if n, err := strconv.Atoi(r.URL.Query().Get("maxResults")); err == nil {
		size = min(size, n)
	}
	start = min(start, len(items))
	end := min(start+size, len(items))
	return append([]M{}, items[start:end]...), len(items)
}

func (s *Server) issue(i *Issue, history bool) M {
	fields := M{}
	for k, v := range i.Fields {
		fields[k] = v
	}
	// 內嵌清單只給第一頁，其餘要另外分頁讀取
	first := func(items []M) []M { return append([]M{}, items[:min(len(items), 2)]...) }
	fields["comment"] = M{"comments": first(i.Comments), "total": len(i.Comments)}
	fields["worklog"] = M{"worklogs": first(i.Worklogs), "total": len(i.Worklogs)}
	out := M{"id": i.ID, "key": i.Key, "fields": fields}
	if history {
		out["changelog"] = M{"histories": i.Histories}
	}
	return out
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.Lock()
	defer s.Unlock()
	s.Requests = append(s.Requests, r.Method+" "+r.URL.Path)
	reply := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	if r.Method != http.MethodGet && !s.Writable {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+Token {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if code := s.Fail[r.URL.Path]; code != 0 {
		w.WriteHeader(code)
		return
	}
	if path, ok := strings.CutPrefix(r.URL.Path, "/rest/agile/1.0/"); ok {
		s.agile(w, r, strings.Split(path, "/"), reply)
		return
	}
	path, api := strings.CutPrefix(r.URL.Path, "/rest/api/2/")
	if !api {
		if id, ok := strings.CutPrefix(r.URL.Path, "/secure/attachment/"); ok {
			if content, ok := s.Files[id]; ok {
				_, _ = w.Write([]byte(content))
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
		return
	}
	parts := strings.Split(path, "/")
	if r.Method != http.MethodGet {
		s.write(w, r, parts)
		return
	}
	switch parts[0] {
	case "filter":
		if jql, ok := s.Filters[parts[1]]; ok {
			reply(M{"jql": jql})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	case "myself":
		reply(M{"name": "svc"})
	case "field":
		reply(s.Fields)
	case "status":
		reply(s.Statuses)
	case "priority":
		reply(s.Priorities)
	case "resolution":
		reply(s.Resolutions)
	case "issueLinkType":
		reply(M{"issueLinkTypes": s.LinkTypes})
	case "project":
		if len(parts) == 3 && parts[2] == "statuses" {
			reply(append([]M{}, s.TypeStatuses[parts[1]]...))
			return
		}
		if p, ok := s.Projects[parts[len(parts)-1]]; ok {
			reply(p)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	case "search":
		jql := r.URL.Query().Get("jql")
		var keys []string
		for k := range s.Issues {
			keys = append(keys, k)
		}
		slices.SortFunc(keys, func(a, b string) int { return strings.Compare(s.Issues[a].ID, s.Issues[b].ID) })
		var projects, only []string
		if m := keyList.FindStringSubmatch(jql); m != nil {
			projects = list(m[1])
		}
		if m := issueKeys.FindStringSubmatch(jql); m != nil {
			only = list(m[1])
		}
		var found []M
		for _, k := range keys {
			i := s.Issues[k]
			project, _, _ := strings.Cut(k, "-")
			if m := label.FindStringSubmatch(jql); m != nil && !hasLabel(i, m[1]) {
				continue
			}
			if !i.OutOfScope && slices.Contains(projects, project) && (only == nil || slices.Contains(only, k)) {
				found = append(found, s.issue(i, false))
			}
		}
		items, total := page(found, r, s.PageSize)
		reply(M{"total": total, "issues": items})
	case "issue":
		i, ok := s.Issues[parts[1]]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if len(parts) == 2 {
			if r.URL.Query().Get("expand") == "transitions.fields" {
				status, _ := i.Fields["status"].(M)
				id, _ := status["id"].(string)
				reply(M{"fields": M{"status": status}, "transitions": append([]M{}, s.Transitions[id]...)})
				return
			}
			reply(s.issue(i, r.URL.Query().Get("expand") == "changelog"))
			return
		}
		switch parts[2] {
		case "comment":
			items, total := page(i.Comments, r, s.PageSize)
			reply(M{"comments": items, "total": total})
		case "worklog":
			items, total := page(i.Worklogs, r, s.PageSize)
			reply(M{"worklogs": items, "total": total})
		case "remotelink":
			reply(append([]M{}, i.RemoteLinks...))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (s *Server) agile(w http.ResponseWriter, r *http.Request, parts []string, reply func(any)) {
	board := func(id string) M {
		for _, b := range s.Boards {
			if fmt.Sprint(b["id"]) == id {
				return b
			}
		}
		return nil
	}
	issues := func(keys []string) {
		items := []M{}
		for _, k := range keys {
			items = append(items, M{"key": k})
		}
		found, total := page(items, r, s.PageSize)
		reply(M{"issues": found, "total": total})
	}
	list := func(items []M) {
		found, total := page(items, r, s.PageSize)
		start, _ := strconv.Atoi(r.URL.Query().Get("startAt"))
		reply(M{"values": found, "isLast": start+len(found) >= total})
	}
	switch {
	case len(parts) == 1 && parts[0] == "board":
		var found []M
		for _, b := range s.Boards {
			if b["project"] == r.URL.Query().Get("projectKeyOrId") {
				found = append(found, M{"id": b["id"], "name": b["name"], "type": b["type"]})
			}
		}
		list(found)
	case len(parts) == 3 && parts[0] == "sprint" && parts[2] == "issue":
		issues(s.Sprint[parts[1]])
	case len(parts) == 3 && parts[0] == "board" && board(parts[1]) != nil:
		b := board(parts[1])
		switch parts[2] {
		case "configuration":
			reply(M{"filter": M{"id": b["filter"]}, "columnConfig": M{"columns": b["columns"]}})
		case "sprint":
			sprints, _ := b["sprints"].([]M)
			list(sprints)
		case "issue":
			keys, _ := b["issues"].([]string)
			issues(keys)
		}
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}
