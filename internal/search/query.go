package search

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"time"

	"github.com/linuxxunil/oh-my-jira/internal/issue"
	"github.com/linuxxunil/oh-my-jira/internal/jql"
	"github.com/linuxxunil/oh-my-jira/internal/perm"
)

// MaxTotal 是總數的計算上限。
const MaxTotal = 10000

type Page struct {
	IDs         []int64
	Total       int
	TotalCapped bool
	Next        string
}

// Search 執行 JQL。權限在查詢當下帶入，結果只含使用者可瀏覽的專案。
func (s *Service) Search(ctx context.Context, a issue.Actor, text, cursor string, size int) (Page, error) {
	page := Page{IDs: []int64{}}
	q, err := jql.Parse(text)
	if err != nil {
		return page, err
	}
	location := s.Location
	if location == nil {
		location = time.UTC
	}
	c := &compiler{s: s, ctx: ctx, a: a, now: time.Now().In(location)}
	where, err := c.compile(q.Where)
	if err != nil {
		return page, err
	}
	sort, err := sorting(q.Order)
	if err != nil {
		return page, err
	}
	filters := []m{where}
	if ids, admin := a.Perms.Projects(perm.Browse); !admin {
		filters = append(filters, terms("projectId", ids))
	}
	body := m{"query": all(filters...), "sort": sort, "size": size, "track_total_hits": MaxTotal, "_source": false}
	if cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		var after []any
		if err != nil || json.Unmarshal(raw, &after) != nil {
			return page, &jql.Error{Code: "jql_syntax", Detail: "cursor"}
		}
		body["search_after"] = after
	}
	var res struct {
		Hits struct {
			Total struct {
				Value    int    `json:"value"`
				Relation string `json:"relation"`
			} `json:"total"`
			Hits []struct {
				ID   string            `json:"_id"`
				Sort []json.RawMessage `json:"sort"`
			} `json:"hits"`
		} `json:"hits"`
	}
	if err := s.do(ctx, "POST", "/"+s.Index+"/_search", body, &res); err != nil {
		if isStatus(err, 404) {
			return page, ErrUnavailable
		}
		return page, err
	}
	page.Total, page.TotalCapped = res.Hits.Total.Value, res.Hits.Total.Relation == "gte"
	for _, hit := range res.Hits.Hits {
		var id int64
		if err := json.Unmarshal([]byte(hit.ID), &id); err != nil {
			return page, err
		}
		page.IDs = append(page.IDs, id)
	}
	if n := len(res.Hits.Hits); n == size && n > 0 {
		raw, err := json.Marshal(res.Hits.Hits[n-1].Sort)
		if err != nil {
			return page, err
		}
		page.Next = base64.RawURLEncoding.EncodeToString(raw)
	}
	return page, nil
}
