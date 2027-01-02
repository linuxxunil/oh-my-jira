package hqtest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

var label = regexp.MustCompile(`labels = "([^"]+)"`)

func hasLabel(i *Issue, want string) bool {
	raw, _ := json.Marshal(i.Fields["labels"])
	var list []string
	_ = json.Unmarshal(raw, &list)
	return slices.Contains(list, want)
}

// write 處理寫入請求；呼叫端已持有鎖。
func (s *Server) write(w http.ResponseWriter, r *http.Request, parts []string) {
	var body struct {
		Fields     M                 `json:"fields"`
		Body       string            `json:"body"`
		Transition map[string]string `json:"transition"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	for f := range body.Fields {
		if s.ReadOnlyFields[f] {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
	}
	lost := s.Lose[r.Method+" "+r.URL.Path]
	reply := func(code int, v any) {
		if lost {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(code)
		if v != nil {
			_ = json.NewEncoder(w).Encode(v)
		}
	}
	if len(parts) == 1 && parts[0] == "issue" && r.Method == http.MethodPost {
		s.created++
		project, _ := body.Fields["project"].(map[string]any)
		key := fmt.Sprintf("%s-%d", project["key"], 100+s.created)
		fields := M{}
		for k, v := range body.Fields {
			fields[k] = v
		}
		fields["project"] = M{"id": "1" + fmt.Sprint(project["key"]), "key": project["key"]}
		fields["status"] = s.Statuses[0]
		s.Issues[key] = &Issue{ID: fmt.Sprint(9000 + s.created), Key: key, Fields: fields}
		reply(http.StatusCreated, M{"id": s.Issues[key].ID, "key": key})
		return
	}
	if len(parts) < 2 || s.Issues[parts[1]] == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	i := s.Issues[parts[1]]
	switch {
	case len(parts) == 2 && r.Method == http.MethodPut:
		for k, v := range body.Fields {
			i.Fields[k] = v
		}
		reply(http.StatusNoContent, nil)
	case len(parts) == 3 && parts[2] == "comment" && r.Method == http.MethodPost:
		s.created++
		c := M{"id": fmt.Sprintf("new%d", s.created), "body": body.Body, "author": M{"name": "svc"},
			"created": "2026-05-01T10:00:00.000+0800", "updated": "2026-05-01T10:00:00.000+0800"}
		i.Comments = append(i.Comments, c)
		reply(http.StatusCreated, c)
	case len(parts) == 3 && parts[2] == "transitions" && r.Method == http.MethodPost:
		status, _ := i.Fields["status"].(M)
		for _, t := range s.Transitions[fmt.Sprint(status["id"])] {
			if fmt.Sprint(t["id"]) == body.Transition["id"] {
				i.Fields["status"] = t["to"]
				for k, v := range body.Fields {
					i.Fields[k] = v
				}
				reply(http.StatusNoContent, nil)
				return
			}
		}
		w.WriteHeader(http.StatusBadRequest)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

// Writes 回傳收到的寫入請求。
func (s *Server) Writes() []string {
	s.Lock()
	defer s.Unlock()
	var out []string
	for _, r := range s.Requests {
		if !strings.HasPrefix(r, "GET ") {
			out = append(out, r)
		}
	}
	return out
}
