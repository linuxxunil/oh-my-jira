package hq

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// Writer 是唯一能寫入總部的型別。開發環境或未明確開啟時建不出來。
// 寫入一律不自動重試：結果不明時由呼叫端重新讀取總部後判斷。沒有任何刪除方法。
type Writer struct{ c *Client }

func NewWriter(c *Client, env string, enabled bool) (*Writer, error) {
	if c == nil {
		return nil, errors.New("未設定總部網址")
	}
	if env != "uat" && env != "prod" {
		return nil, errors.New("開發環境不寫入總部")
	}
	if !enabled {
		return nil, errors.New("未開啟回寫（OHJ_HQ_WRITE）")
	}
	return &Writer{c}, nil
}

// Rejected 是總部明確拒絕（4xx）：確定沒有寫入。其他錯誤代表結果不明。
type Rejected struct {
	Code    int
	Message string
}

func (e *Rejected) Error() string {
	return fmt.Sprintf("總部拒絕寫入（%d）%s", e.Code, e.Message)
}

func (w *Writer) send(ctx context.Context, token, method, path string, body, out any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	c := w.c
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if err := c.pace(ctx); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	// 禁止傳輸層自行重送
	req.GetBody = nil
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return ErrUnauthorized
	case res.StatusCode >= 400 && res.StatusCode < 500:
		message, _ := io.ReadAll(io.LimitReader(res.Body, 500))
		return &Rejected{res.StatusCode, string(message)}
	case res.StatusCode < 200 || res.StatusCode >= 300:
		return fmt.Errorf("總部回應 %d", res.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, maxBody)).Decode(out)
}

// UpdateIssue 修改欄位。notify 為 false 時要求總部不寄通知（需專案管理權限）。
func (w *Writer) UpdateIssue(ctx context.Context, token, key string, fields map[string]any, notify bool) error {
	path := "/rest/api/2/issue/" + url.PathEscape(key)
	if !notify {
		path += "?notifyUsers=false"
	}
	return w.send(ctx, token, http.MethodPut, path, map[string]any{"fields": fields}, nil)
}

func (w *Writer) CreateIssue(ctx context.Context, token string, fields map[string]any) (id, key string, err error) {
	var out struct {
		ID  string `json:"id"`
		Key string `json:"key"`
	}
	err = w.send(ctx, token, http.MethodPost, "/rest/api/2/issue", map[string]any{"fields": fields}, &out)
	if err == nil && (out.ID == "" || out.Key == "") {
		err = errors.New("總部建立回應缺少編號")
	}
	return out.ID, out.Key, err
}

func (w *Writer) AddComment(ctx context.Context, token, key, body string) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := w.send(ctx, token, http.MethodPost, "/rest/api/2/issue/"+url.PathEscape(key)+"/comment", map[string]any{"body": body}, &out)
	if err == nil && out.ID == "" {
		err = errors.New("總部留言回應缺少編號")
	}
	return out.ID, err
}

func (w *Writer) Transition(ctx context.Context, token, key, id string, fields map[string]any) error {
	body := map[string]any{"transition": map[string]string{"id": id}}
	if len(fields) > 0 {
		body["fields"] = fields
	}
	return w.send(ctx, token, http.MethodPost, "/rest/api/2/issue/"+url.PathEscape(key)+"/transitions", body, nil)
}
