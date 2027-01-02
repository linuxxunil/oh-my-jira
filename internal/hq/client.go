// Package hq 是唯一呼叫總部 Jira 的地方。
//
// 回應格式依 Jira Server 9.12 公開文件撰寫，尚未對真實總部實測。
package hq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	ErrUnauthorized = errors.New("總部拒絕權杖")
	ErrForbidden    = errors.New("總部拒絕存取")
	// ErrNotFound 同時代表不存在與無權瀏覽，不可據此判定資料已刪除。
	ErrNotFound = errors.New("總部找不到資料")
)

const maxBody = 32 << 20

// Client 只提供讀取：沒有任何送出寫入請求的方法。
type Client struct {
	BaseURL string
	HTTP    *http.Client
	// MinInterval 是兩次請求開始之間的最短間隔。
	MinInterval time.Duration
	// MaxRetries 是限流或服務不可用時的重試次數。
	MaxRetries int
	// Backoff 是第一次重試前的等待時間，之後倍增。
	Backoff time.Duration

	slots chan struct{}
	mu    sync.Mutex
	next  time.Time
}

// New 建立連線；concurrency 是同時進行中的請求上限。
func New(baseURL string, concurrency int, minInterval time.Duration) *Client {
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), MinInterval: minInterval, MaxRetries: 5, Backoff: time.Second,
		slots: make(chan struct{}, max(concurrency, 1)),
		HTTP: &http.Client{
			Timeout:       5 * time.Minute,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, // 不把權杖帶到別的主機
		}}
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

func (c *Client) pace(ctx context.Context) error {
	c.mu.Lock()
	at := c.next
	if now := time.Now(); at.Before(now) {
		at = now
	}
	c.next = at.Add(c.MinInterval)
	c.mu.Unlock()
	return sleep(ctx, time.Until(at))
}

// do 送出 GET 並在限流或暫時故障時退避重試；成功時把回應交給 handle。
func (c *Client) do(ctx context.Context, token, target string, handle func(io.Reader) error) error {
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-ctx.Done():
		return ctx.Err()
	}
	wait := c.Backoff
	for attempt := 0; ; attempt++ {
		if err := c.pace(ctx); err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/json")
		res, err := c.HTTP.Do(req)
		delay := wait
		if err == nil {
			switch res.StatusCode {
			case http.StatusOK:
				err = handle(res.Body)
				res.Body.Close()
				return err
			case http.StatusUnauthorized:
				err = ErrUnauthorized
			case http.StatusForbidden:
				err = ErrForbidden
			case http.StatusNotFound:
				err = ErrNotFound
			default:
				err = fmt.Errorf("總部回應 %d", res.StatusCode)
			}
			res.Body.Close()
			switch res.StatusCode {
			case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
				if s, e := strconv.Atoi(res.Header.Get("Retry-After")); e == nil && s > 0 {
					delay = time.Duration(min(s, 300)) * time.Second
				}
			default:
				return err
			}
		}
		if ctx.Err() != nil || attempt >= c.MaxRetries {
			return err
		}
		if e := sleep(ctx, delay); e != nil {
			return e
		}
		wait = min(wait*2, time.Minute)
	}
}

func (c *Client) get(ctx context.Context, token, path string, query url.Values, out any) error {
	target := c.BaseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	return c.do(ctx, token, target, func(r io.Reader) error { return json.NewDecoder(io.LimitReader(r, maxBody)).Decode(out) })
}

// Download 下載附件。網址必須與總部同一主機，避免把權杖送到別處。
func (c *Client) Download(ctx context.Context, token, contentURL string, handle func(io.Reader) error) error {
	base, err := url.Parse(c.BaseURL)
	if err != nil {
		return err
	}
	u, err := url.Parse(contentURL)
	if err != nil || u.Scheme != base.Scheme || u.Host != base.Host {
		return errors.New("附件網址不在總部主機")
	}
	return c.do(ctx, token, contentURL, handle)
}

// Myself 以權杖查詢本人，用來驗證權杖。
func (c *Client) Myself(ctx context.Context, token string) (string, error) {
	var me User
	err := c.get(ctx, token, "/rest/api/2/myself", nil, &me)
	if errors.Is(err, ErrForbidden) {
		err = ErrUnauthorized
	}
	return me.Name, err
}

type User struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
}

type Named struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

type Status struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	StatusCategory struct {
		Key string `json:"key"`
	} `json:"statusCategory"`
}

type IssueType struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Subtask bool   `json:"subtask"`
}

type Version struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Released    bool   `json:"released"`
	Archived    bool   `json:"archived"`
	StartDate   string `json:"startDate"`
	ReleaseDate string `json:"releaseDate"`
}

type Project struct {
	ID          string      `json:"id"`
	Key         string      `json:"key"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Lead        *User       `json:"lead"`
	Components  []Named     `json:"components"`
	Versions    []Version   `json:"versions"`
	IssueTypes  []IssueType `json:"issueTypes"`
}

type Field struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Custom bool   `json:"custom"`
	Schema struct {
		Type   string `json:"type"`
		Custom string `json:"custom"`
		Items  string `json:"items"`
	} `json:"schema"`
}

type LinkType struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Inward  string `json:"inward"`
	Outward string `json:"outward"`
}

type Comment struct {
	ID         string          `json:"id"`
	Author     *User           `json:"author"`
	Body       string          `json:"body"`
	Created    string          `json:"created"`
	Updated    string          `json:"updated"`
	Visibility json.RawMessage `json:"visibility"`
}

type Worklog struct {
	ID         string          `json:"id"`
	Author     *User           `json:"author"`
	Comment    string          `json:"comment"`
	Started    string          `json:"started"`
	Seconds    int             `json:"timeSpentSeconds"`
	Visibility json.RawMessage `json:"visibility"`
}

type History struct {
	ID      string `json:"id"`
	Author  *User  `json:"author"`
	Created string `json:"created"`
	Items   []struct {
		Field      string `json:"field"`
		FromString string `json:"fromString"`
		ToString   string `json:"toString"`
	} `json:"items"`
}

type RemoteLink struct {
	ID     int64 `json:"id"`
	Object struct {
		URL   string `json:"url"`
		Title string `json:"title"`
	} `json:"object"`
}

type Issue struct {
	ID        string                     `json:"id"`
	Key       string                     `json:"key"`
	Fields    map[string]json.RawMessage `json:"fields"`
	Changelog struct {
		Histories []History `json:"histories"`
	} `json:"changelog"`
}

type SearchPage struct {
	Total  int     `json:"total"`
	Issues []Issue `json:"issues"`
}

// Search 查詢一頁；總部可能回傳少於要求的筆數。
func (c *Client) Search(ctx context.Context, token, jql string, startAt, maxResults int, fields string) (SearchPage, error) {
	var page SearchPage
	err := c.get(ctx, token, "/rest/api/2/search", url.Values{"jql": {jql}, "startAt": {strconv.Itoa(startAt)},
		"maxResults": {strconv.Itoa(maxResults)}, "fields": {fields}}, &page)
	return page, err
}

// Issue 讀取單一 issue；history 為 true 時一併取得變更歷史。
func (c *Client) Issue(ctx context.Context, token, key, fields string, history bool) (Issue, error) {
	var i Issue
	q := url.Values{"fields": {fields}}
	if history {
		q.Set("expand", "changelog")
	}
	err := c.get(ctx, token, "/rest/api/2/issue/"+url.PathEscape(key), q, &i)
	return i, err
}

// paged 讀完分頁清單。
func paged[T any](ctx context.Context, c *Client, token, path, field string) ([]T, error) {
	var all []T
	for {
		var page map[string]json.RawMessage
		if err := c.get(ctx, token, path, url.Values{"startAt": {strconv.Itoa(len(all))}, "maxResults": {"100"}}, &page); err != nil {
			return nil, err
		}
		var items []T
		var total int
		if err := json.Unmarshal(page[field], &items); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(page["total"], &total)
		all = append(all, items...)
		if len(items) == 0 || len(all) >= total {
			return all, nil
		}
	}
}

func (c *Client) Comments(ctx context.Context, token, key string) ([]Comment, error) {
	return paged[Comment](ctx, c, token, "/rest/api/2/issue/"+url.PathEscape(key)+"/comment", "comments")
}

func (c *Client) Worklogs(ctx context.Context, token, key string) ([]Worklog, error) {
	return paged[Worklog](ctx, c, token, "/rest/api/2/issue/"+url.PathEscape(key)+"/worklog", "worklogs")
}

func (c *Client) RemoteLinks(ctx context.Context, token, key string) ([]RemoteLink, error) {
	var out []RemoteLink
	err := c.get(ctx, token, "/rest/api/2/issue/"+url.PathEscape(key)+"/remotelink", nil, &out)
	return out, err
}

func (c *Client) Project(ctx context.Context, token, key string) (Project, error) {
	var p Project
	err := c.get(ctx, token, "/rest/api/2/project/"+url.PathEscape(key), nil, &p)
	return p, err
}

func (c *Client) Fields(ctx context.Context, token string) (out []Field, err error) {
	return out, c.get(ctx, token, "/rest/api/2/field", nil, &out)
}

func (c *Client) Statuses(ctx context.Context, token string) (out []Status, err error) {
	return out, c.get(ctx, token, "/rest/api/2/status", nil, &out)
}

func (c *Client) Priorities(ctx context.Context, token string) (out []Named, err error) {
	return out, c.get(ctx, token, "/rest/api/2/priority", nil, &out)
}

func (c *Client) Resolutions(ctx context.Context, token string) (out []Named, err error) {
	return out, c.get(ctx, token, "/rest/api/2/resolution", nil, &out)
}

func (c *Client) LinkTypes(ctx context.Context, token string) ([]LinkType, error) {
	var out struct {
		Types []LinkType `json:"issueLinkTypes"`
	}
	err := c.get(ctx, token, "/rest/api/2/issueLinkType", nil, &out)
	return out.Types, err
}

// ProjectStatuses 是一個 issue 類型的 workflow 所含狀態。
type ProjectStatuses struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Subtask  bool     `json:"subtask"`
	Statuses []Status `json:"statuses"`
}

type TransitionField struct {
	Required bool `json:"required"`
}

type Transition struct {
	ID     string                     `json:"id"`
	Name   string                     `json:"name"`
	To     Status                     `json:"to"`
	Fields map[string]TransitionField `json:"fields"`
}

// IssueTransitions 是一張 issue 目前的狀態與服務帳號可執行的轉換。
type IssueTransitions struct {
	Fields struct {
		Status Status `json:"status"`
	} `json:"fields"`
	Transitions []Transition `json:"transitions"`
}

func (c *Client) ProjectStatuses(ctx context.Context, token, key string) ([]ProjectStatuses, error) {
	var out []ProjectStatuses
	err := c.get(ctx, token, "/rest/api/2/project/"+url.PathEscape(key)+"/statuses", nil, &out)
	return out, err
}

func (c *Client) Transitions(ctx context.Context, token, key string) (IssueTransitions, error) {
	var out IssueTransitions
	err := c.get(ctx, token, "/rest/api/2/issue/"+url.PathEscape(key), url.Values{"fields": {"status"}, "expand": {"transitions.fields"}}, &out)
	return out, err
}

// 以下為 Jira Software 的 Agile API（唯讀）。

type AgileBoard struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}

type BoardColumn struct {
	Name     string `json:"name"`
	Statuses []struct {
		ID string `json:"id"`
	} `json:"statuses"`
	Max int `json:"max"`
}

type BoardConfig struct {
	Filter struct {
		ID string `json:"id"`
	} `json:"filter"`
	ColumnConfig struct {
		Columns []BoardColumn `json:"columns"`
	} `json:"columnConfig"`
}

type AgileSprint struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	Goal          string `json:"goal"`
	State         string `json:"state"`
	StartDate     string `json:"startDate"`
	EndDate       string `json:"endDate"`
	CompleteDate  string `json:"completeDate"`
	OriginBoardID int64  `json:"originBoardId"`
}

// values 讀取 {isLast, values} 形式的分頁清單。
func values[T any](ctx context.Context, c *Client, token, path string, query url.Values) ([]T, error) {
	var out []T
	for {
		q := url.Values{"startAt": {strconv.Itoa(len(out))}, "maxResults": {"50"}}
		for k, v := range query {
			q[k] = v
		}
		var page struct {
			IsLast bool `json:"isLast"`
			Values []T  `json:"values"`
		}
		if err := c.get(ctx, token, path, q, &page); err != nil {
			return nil, err
		}
		out = append(out, page.Values...)
		if page.IsLast || len(page.Values) == 0 {
			return out, nil
		}
	}
}

func (c *Client) Boards(ctx context.Context, token, project string) ([]AgileBoard, error) {
	return values[AgileBoard](ctx, c, token, "/rest/agile/1.0/board", url.Values{"projectKeyOrId": {project}})
}

func (c *Client) BoardConfig(ctx context.Context, token string, board int64) (BoardConfig, error) {
	var out BoardConfig
	err := c.get(ctx, token, fmt.Sprintf("/rest/agile/1.0/board/%d/configuration", board), nil, &out)
	return out, err
}

func (c *Client) FilterJQL(ctx context.Context, token, id string) (string, error) {
	var out struct {
		JQL string `json:"jql"`
	}
	err := c.get(ctx, token, "/rest/api/2/filter/"+url.PathEscape(id), nil, &out)
	return out.JQL, err
}

func (c *Client) Sprints(ctx context.Context, token string, board int64) ([]AgileSprint, error) {
	return values[AgileSprint](ctx, c, token, fmt.Sprintf("/rest/agile/1.0/board/%d/sprint", board), nil)
}

// IssueKeys 依回傳順序（排序由總部決定）列出 board 或 sprint 的 issue 編號；path 例如 "board/1"。
func (c *Client) IssueKeys(ctx context.Context, token, path string) ([]string, error) {
	var keys []string
	for {
		var page struct {
			Total  int `json:"total"`
			Issues []struct {
				Key string `json:"key"`
			} `json:"issues"`
		}
		q := url.Values{"startAt": {strconv.Itoa(len(keys))}, "maxResults": {"100"}, "fields": {"key"}}
		if err := c.get(ctx, token, "/rest/agile/1.0/"+path+"/issue", q, &page); err != nil {
			return nil, err
		}
		for _, i := range page.Issues {
			keys = append(keys, i.Key)
		}
		if len(page.Issues) == 0 || len(keys) >= page.Total {
			return keys, nil
		}
	}
}
