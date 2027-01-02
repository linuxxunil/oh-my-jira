// Package search 把 issue 投影到 OpenSearch 並執行 JQL。PostgreSQL 是唯一正式資料來源。
package search

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrUnavailable 代表搜尋服務無法使用；呼叫端必須明確告知，不可當成沒有結果。
var ErrUnavailable = errors.New("search_unavailable")

type Service struct {
	Pool     *pgxpool.Pool
	URL      string
	Index    string // 別名
	Location *time.Location
	HTTP     *http.Client
}

func (s *Service) client() *http.Client {
	if s.HTTP != nil {
		return s.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

type statusError struct {
	code int
	body string
}

func (e *statusError) Error() string { return fmt.Sprintf("opensearch %d: %s", e.code, e.body) }

// do 呼叫 OpenSearch。body 可為 []byte（NDJSON）或任意可序列化值。
func (s *Service) do(ctx context.Context, method, path string, body, out any) error {
	if s.URL == "" {
		return ErrUnavailable
	}
	var reader io.Reader
	contentType := "application/json"
	switch b := body.(type) {
	case nil:
	case []byte:
		reader, contentType = bytes.NewReader(b), "application/x-ndjson"
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(s.URL, "/")+path, reader)
	if err != nil {
		return err
	}
	if reader != nil {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := s.client().Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if res.StatusCode >= 500 || res.StatusCode == http.StatusTooManyRequests {
		return fmt.Errorf("%w: %d", ErrUnavailable, res.StatusCode)
	}
	if res.StatusCode >= 300 {
		return &statusError{res.StatusCode, string(raw[:min(len(raw), 500)])}
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func isStatus(err error, code int) bool {
	var e *statusError
	return errors.As(err, &e) && e.code == code
}
