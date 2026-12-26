// devseed 建立本機示範用的管理員與虛構資料。只在 OHJ_ENV=dev 執行，重複執行不會重建。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/cookiejar"
	"os"
	"time"

	"github.com/linuxxunil/oh-my-jira/internal/app"
	"github.com/linuxxunil/oh-my-jira/internal/auth"
	"github.com/linuxxunil/oh-my-jira/internal/config"
)

const (
	adminName     = "admin"
	adminPassword = "admin-password-1"
)

type client struct {
	base string
	http http.Client
}

func newClient(base string) *client {
	jar, _ := cookiejar.New(nil)
	return &client{base: base, http: http.Client{Jar: jar, Timeout: 30 * time.Second}}
}

// do 呼叫 API；失敗即結束，示範資料不需要部分成功。
func (c *client) do(method, path string, body, out any) {
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			log.Fatal(err)
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.base+"/api"+path, r)
	if err != nil {
		log.Fatal(err)
	}
	req.Header.Set("X-OHJ", "1")
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		log.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode >= 300 {
		log.Fatalf("%s %s: %s %s", method, path, res.Status, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			log.Fatalf("%s %s: %v", method, path, err)
		}
	}
}

type created struct {
	ID  int64  `json:"id"`
	Key string `json:"key"`
}

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	if cfg.Env != config.Dev {
		log.Fatal("devseed 只能在 OHJ_ENV=dev 執行")
	}
	ctx := context.Background()
	a, err := app.New(ctx, cfg)
	if err != nil {
		log.Fatal(err)
	}
	defer a.Close()
	if err := a.Auth.CreateLocalAdmin(ctx, adminName, adminPassword); err != nil && !errors.Is(err, auth.ErrNameTaken) {
		log.Fatal(err)
	}
	base := os.Getenv("OHJ_SEED_URL")
	if base == "" {
		base = "http://api:8080"
	}
	seed(base)
}

// advance 讓看板與 burndown 有內容：兩張完成、兩張進行中。需在 sprint 開始後執行。
func advance(c *client, keys []string) {
	for n, key := range keys {
		target := int64(3)
		if n >= 2 {
			target = 2
		}
		if n >= 4 {
			return
		}
		var view struct {
			Transitions []struct {
				ID string `json:"id"`
				To int64  `json:"to"`
			} `json:"transitions"`
		}
		c.do("GET", "/issues/"+key, nil, &view)
		for _, t := range view.Transitions {
			if t.To == target {
				c.do("POST", "/issues/"+key+"/transitions", map[string]any{"transitionId": t.ID, "fields": map[string]any{}}, nil)
				c.do("POST", "/issues/"+key+"/comments", map[string]any{"body": "進度已更新（示範留言）。"}, nil)
				break
			}
		}
	}
}

func seed(base string) {
	// 目錄帳號登入一次後才會出現在使用者清單
	for _, u := range []string{"amy", "bob"} {
		newClient(base).do("POST", "/login", map[string]string{"username": u, "password": u + "-pass"}, nil)
	}
	c := newClient(base)
	c.do("POST", "/login", map[string]string{"username": adminName, "password": adminPassword}, nil)
	var projects []struct{ Key string }
	c.do("GET", "/projects", nil, &projects)
	for _, p := range projects {
		if p.Key == "DEMO" {
			log.Print("示範資料已存在")
			return
		}
	}
	c.do("POST", "/projects", map[string]any{"key": "DEMO", "name": "示範專案", "description": "虛構資料，可任意修改"}, nil)
	var users []struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
	}
	c.do("GET", "/users", nil, &users)
	who := map[string]int64{}
	for _, u := range users {
		who[u.Username] = u.ID
		if u.Username != adminName {
			c.do("POST", "/projects/DEMO/actors", map[string]any{"roleId": 2, "userId": u.ID}, nil)
		}
	}
	var meta struct {
		Types []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"types"`
	}
	c.do("GET", "/projects/DEMO/config", nil, &meta)
	types := map[string]int64{}
	for _, t := range meta.Types {
		types[t.Name] = t.ID
	}
	var v1, v2 created
	c.do("POST", "/projects/DEMO/versions", map[string]any{"name": "1.0"}, &v1)
	c.do("POST", "/projects/DEMO/versions", map[string]any{"name": "1.1"}, &v2)

	create := func(typ string, fields map[string]any) created {
		var i created
		c.do("POST", "/issues", map[string]any{"projectKey": "DEMO", "typeId": types[typ], "fields": fields}, &i)
		return i
	}
	var board, sprint created
	c.do("POST", "/boards", map[string]any{"name": "示範 Scrum 看板", "type": "scrum", "projectKey": "DEMO"}, &board)
	c.do("POST", "/boards", map[string]any{"name": "示範 Kanban 看板", "type": "kanban", "projectKey": "DEMO"}, nil)
	c.do("POST", fmt.Sprintf("/boards/%d/sprints", board.ID), map[string]any{}, &sprint)

	people := []int64{who["amy"], who["bob"]}
	n := 0
	var started []string
	for _, e := range []struct {
		epic    string
		stories []string
	}{
		{"會員登入改版", []string{"登入頁支援雙因素驗證", "忘記密碼寄送連結", "登入失敗次數限制", "記住我的裝置"}},
		{"報表匯出", []string{"匯出月報 CSV", "排程寄送週報", "大量資料分批匯出"}},
		{"行動版介面", []string{"看板在平板上可拖放", "手機瀏覽議題詳情", "離線時顯示提示"}},
	} {
		epic := create("Epic", map[string]any{"summary": e.epic})
		for _, summary := range e.stories {
			version := v1.ID
			if n%3 == 2 {
				version = v2.ID
			}
			story := create("Story", map[string]any{"summary": summary, "epicId": epic.ID, "assigneeId": people[n%2],
				"originalEstimate": 3600 * (2 + n%5*2), "fixVersionIds": []int64{version},
				"description": "h3. 需求\n" + summary + "。\n\n* 虛構示範內容\n* 可任意修改"})
			if n < 6 {
				c.do("PUT", "/issues/"+story.Key+"/schedule", map[string]any{"sprint": sprint.ID}, nil)
				started = append(started, story.Key)
			}
			if n%4 == 0 {
				create("Sub-task", map[string]any{"summary": "撰寫測試：" + summary, "parentId": story.ID})
			}
			n++
		}
	}
	create("Bug", map[string]any{"summary": "匯出檔案中文亂碼", "assigneeId": who["bob"], "fixVersionIds": []int64{v1.ID}})
	create("Task", map[string]any{"summary": "整理部署文件"})

	c.do("POST", fmt.Sprintf("/sprints/%d/start", sprint.ID), map[string]any{"endAt": time.Now().AddDate(0, 0, 14)}, nil)
	advance(c, started)
	var structure created
	c.do("POST", "/structures", map[string]any{"name": "示範結構", "everyoneLevel": "edit"}, &structure)
	nodes := fmt.Sprintf("/structures/%d/nodes", structure.ID)
	c.do("POST", nodes, map[string]any{"kind": "insert", "config": map[string]any{"jql": "project = DEMO AND type = Epic"}}, nil)
	c.do("POST", nodes, map[string]any{"kind": "extend", "config": map[string]any{"relations": []string{"epic", "subtask"}}}, nil)
	log.Print("示範資料建立完成")
}
