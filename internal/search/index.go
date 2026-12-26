package search

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/linuxxunil/oh-my-jira/internal/issue"
	"github.com/linuxxunil/oh-my-jira/internal/store"
)

const (
	lockKey    = 0x6f686a5349445831 // 索引寫入與重建互斥
	rebuildKey = "search_rebuild_target"
	batchSize  = 500
)

func textMapping() map[string]any {
	gram := func(n string) map[string]any { return map[string]any{"type": "text", "analyzer": n} }
	return map[string]any{"type": "text", "analyzer": "g3", "index_options": "docs",
		"fields": map[string]any{"g1": gram("g1"), "g2": gram("g2"), "g3": gram("g3")}}
}

func indexDefinition() map[string]any {
	tokenizers, analyzers := map[string]any{}, map[string]any{}
	for n := 1; n <= 3; n++ {
		name := "g" + strconv.Itoa(n)
		tokenizers[name] = map[string]any{"type": "ngram", "min_gram": n, "max_gram": n}
		analyzers[name] = map[string]any{"type": "custom", "tokenizer": name, "filter": []string{"lowercase"}}
	}
	field := func(t string) map[string]any { return map[string]any{"type": t} }
	props := map[string]any{}
	for _, f := range []string{"id", "projectId", "typeId", "statusId", "resolutionId", "priorityId", "assigneeId", "reporterId", "creatorId",
		"parentId", "epicId", "parentLinkId", "sprintId", "componentIds", "fixVersionIds", "affectedVersionIds", "keyNum", "originalEstimate", "remainingEstimate", "timeSpent"} {
		props[f] = field("long")
	}
	for _, f := range []string{"keys", "keyPrefix", "assigneeName", "reporterName", "rank"} {
		props[f] = field("keyword")
	}
	for _, f := range []string{"created", "updated", "resolved", "due"} {
		props[f] = field("date")
	}
	props["priorityRank"] = field("integer")
	props["voided"] = field("boolean")
	props["labels"] = map[string]any{"type": "keyword", "normalizer": "lower"}
	summary := textMapping()
	summary["fields"].(map[string]any)["sort"] = map[string]any{"type": "keyword", "normalizer": "lower", "ignore_above": 256}
	props["summary"] = summary
	for _, f := range []string{"description", "environment", "comments"} {
		props[f] = textMapping()
	}
	template := func(name, match string, mapping map[string]any) map[string]any {
		return map[string]any{name: map[string]any{"path_match": "custom." + match, "mapping": mapping}}
	}
	return map[string]any{
		"settings": map[string]any{
			"index": map[string]any{"number_of_shards": 1, "number_of_replicas": 0, "mapping.total_fields.limit": 3000},
			"analysis": map[string]any{"tokenizer": tokenizers, "analyzer": analyzers,
				"normalizer": map[string]any{"lower": map[string]any{"type": "custom", "filter": []string{"lowercase"}}}},
		},
		"mappings": map[string]any{
			"dynamic_templates": []any{
				template("keywords", "*_k", map[string]any{"type": "keyword", "normalizer": "lower"}),
				template("numbers", "*_n", field("double")),
				template("dates", "*_d", field("date")),
				template("texts", "*_t", textMapping()),
			},
			"properties": props,
		},
	}
}

// documents 由 PostgreSQL 組出索引文件（只存 ID，改名不需重建）。
func documents(ctx context.Context, db store.DBTX, ids []int64) ([]issue.Issue, []map[string]any, error) {
	issues, err := issue.Query(ctx, db, `WHERE i.id = ANY($1)`, ids)
	if err != nil {
		return nil, nil, err
	}
	type pair struct {
		ID    int64
		Value string
	}
	group := func(query string) (map[int64][]string, error) {
		rows, err := db.Query(ctx, query, ids)
		if err != nil {
			return nil, err
		}
		list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[pair])
		out := map[int64][]string{}
		for _, p := range list {
			out[p.ID] = append(out[p.ID], p.Value)
		}
		return out, err
	}
	comments, err := group(`SELECT issue_id, body FROM comments WHERE issue_id = ANY($1) AND deleted_at IS NULL ORDER BY id`)
	if err != nil {
		return nil, nil, err
	}
	aliases, err := group(`SELECT issue_id, alias FROM issue_aliases WHERE issue_id = ANY($1)`)
	if err != nil {
		return nil, nil, err
	}
	ranks, err := intMap(ctx, db, `SELECT id, rank FROM priorities`)
	if err != nil {
		return nil, nil, err
	}
	sprints, err := intMap(ctx, db, fmt.Sprintf(`SELECT id, sprint_id FROM issues WHERE sprint_id IS NOT NULL AND id IN (%s)`, joinIDs(ids)))
	if err != nil {
		return nil, nil, err
	}
	types := map[string]string{}
	rows, err := db.Query(ctx, `SELECT id::text, type FROM custom_fields`)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var id, t string
		if err := rows.Scan(&id, &t); err != nil {
			return nil, nil, err
		}
		types[id] = t
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	docs := make([]map[string]any, len(issues))
	for n, i := range issues {
		keys := append([]string{i.Key}, aliases[i.ID]...)
		prefix, num := splitKey(i.Key)
		d := map[string]any{
			"id": i.ID, "projectId": i.ProjectID, "typeId": i.TypeID, "statusId": i.StatusID, "keys": keys, "keyPrefix": prefix, "keyNum": num,
			"summary": i.Summary, "description": i.Description, "environment": i.Environment, "comments": comments[i.ID],
			"labels": i.Labels, "componentIds": i.ComponentIDs, "fixVersionIds": i.FixVersionIDs, "affectedVersionIds": i.AffectedVersionIDs,
			"created": i.CreatedAt, "updated": i.UpdatedAt, "voided": i.Voided, "timeSpent": i.TimeSpent, "rank": i.Rank,
		}
		if sprint, ok := sprints[i.ID]; ok {
			d["sprintId"] = sprint
		}
		set := func(k string, v any, present bool) {
			if present {
				d[k] = v
			}
		}
		set("resolutionId", i.ResolutionID, i.ResolutionID != nil)
		set("priorityId", i.PriorityID, i.PriorityID != nil)
		if i.PriorityID != nil {
			d["priorityRank"] = ranks[*i.PriorityID]
		}
		set("assigneeId", i.AssigneeID, i.AssigneeID != nil)
		set("assigneeName", i.AssigneeName, i.AssigneeName != nil)
		set("reporterId", i.ReporterID, i.ReporterID != nil)
		set("reporterName", i.ReporterName, i.ReporterName != nil)
		set("creatorId", i.CreatorID, i.CreatorID != nil)
		set("parentId", i.ParentID, i.ParentID != nil)
		set("epicId", i.EpicID, i.EpicID != nil)
		set("parentLinkId", i.ParentLinkID, i.ParentLinkID != nil)
		set("resolved", i.ResolvedAt, i.ResolvedAt != nil)
		set("due", i.Duedate, i.Duedate != nil)
		set("originalEstimate", i.OriginalEstimate, i.OriginalEstimate != nil)
		set("remainingEstimate", i.RemainingEstimate, i.RemainingEstimate != nil)
		custom := map[string]any{}
		for id, v := range i.Custom {
			key := "cf_" + id
			switch types[id] {
			case "text", "textarea":
				custom[key+"_t"] = v
			case "number":
				custom[key+"_n"] = v
			case "date":
				custom[key+"_d"] = v
			case "select", "multiselect", "labels":
				custom[key+"_k"] = v
			case "user", "version":
				custom[key+"_k"] = fmt.Sprint(int64(asFloat(v)))
			case "cascade":
				if m, ok := v.(map[string]any); ok {
					values := []any{m["parent"]}
					if c, ok := m["child"]; ok && c != "" {
						values = append(values, c)
					}
					custom[key+"_k"] = values
				}
			}
		}
		d["custom"] = custom
		docs[n] = d
	}
	return issues, docs, nil
}

func asFloat(v any) float64 {
	f, _ := v.(float64)
	return f
}

// splitKey 把 ABC-12 或暫時編號 ABC-L3 拆成專案代碼與可排序的序號（暫時編號排在後面）。
func splitKey(key string) (string, int64) {
	at := strings.LastIndexByte(key, '-')
	if at < 0 {
		return key, 0
	}
	rest, offset := key[at+1:], int64(0)
	if r, ok := strings.CutPrefix(rest, "L"); ok {
		rest, offset = r, 1<<40
	}
	n, _ := strconv.ParseInt(rest, 10, 64)
	return key[:at], offset + n
}

func intMap(ctx context.Context, db store.DBTX, query string) (map[int64]int64, error) {
	rows, err := db.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	out := map[int64]int64{}
	var k, v int64
	_, err = pgx.ForEachRow(rows, []any{&k, &v}, func() error { out[k] = v; return nil })
	return out, err
}

type bulkResult struct {
	Errors bool `json:"errors"`
	Items  []map[string]struct {
		ID     string          `json:"_id"`
		Status int             `json:"status"`
		Error  json.RawMessage `json:"error"`
	} `json:"items"`
}

// write 把 issue 寫入指定索引；以 issue version 作外部版本號，舊資料無法覆蓋新資料。
func (s *Service) write(ctx context.Context, db store.DBTX, targets []string, ids []int64) error {
	issues, docs, err := documents(ctx, db, ids)
	if err != nil || len(issues) == 0 {
		return err
	}
	var body bytes.Buffer
	enc := json.NewEncoder(&body)
	for _, target := range targets {
		for n, i := range issues {
			// 別名不存在時不可自動建立同名索引（缺少正確的 mapping）
			action := map[string]any{"_index": target, "_id": strconv.FormatInt(i.ID, 10), "version": i.Version, "version_type": "external_gte"}
			if target == s.Index {
				action["require_alias"] = true
			}
			if err := enc.Encode(map[string]any{"index": action}); err != nil {
				return err
			}
			if err := enc.Encode(docs[n]); err != nil {
				return err
			}
		}
	}
	var res bulkResult
	if err := s.do(ctx, "POST", "/_bulk", body.Bytes(), &res); err != nil {
		return err
	}
	if res.Errors {
		for _, item := range res.Items {
			for _, r := range item {
				switch {
				case r.Status < 300 || r.Status == 409: // 409：索引中已是較新版本
				case r.Status >= 500 || r.Status == 429 || r.Status == 404:
					return fmt.Errorf("%w: bulk %d", ErrUnavailable, r.Status)
				default:
					// 單筆永久性錯誤不阻塞佇列；每日比對會再次嘗試並記錄
					slog.Error("索引失敗", "issue", r.ID, "status", r.Status, "error", string(r.Error))
				}
			}
		}
	}
	return nil
}

// locked 在持有索引鎖的交易中執行。
func (s *Service) locked(ctx context.Context, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, int64(lockKey)); err != nil {
			return err
		}
		return fn(tx)
	})
}

func appState(ctx context.Context, db store.DBTX, key string) (string, error) {
	var v string
	err := db.QueryRow(ctx, `SELECT value FROM app_state WHERE key=$1`, key).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func setState(ctx context.Context, db store.DBTX, key, value string) error {
	_, err := db.Exec(ctx, `INSERT INTO app_state (key, value) VALUES ($1,$2)
		ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value, updated_at=now()`, key, value)
	return err
}

// Drain 把 outbox 中的變更寫入索引，直到清空。
func (s *Service) Drain(ctx context.Context) error {
	for {
		n := 0
		err := s.locked(ctx, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `SELECT id, issue_id FROM search_outbox ORDER BY id LIMIT $1`, batchSize)
			if err != nil {
				return err
			}
			var rowIDs, ids []int64
			seen := map[int64]bool{}
			var row, id int64
			if _, err := pgx.ForEachRow(rows, []any{&row, &id}, func() error {
				rowIDs = append(rowIDs, row)
				if !seen[id] {
					seen[id] = true
					ids = append(ids, id)
				}
				return nil
			}); err != nil {
				return err
			}
			n = len(rowIDs)
			if n == 0 {
				return nil
			}
			targets := []string{s.Index}
			rebuilding, err := appState(ctx, tx, rebuildKey)
			if err != nil {
				return err
			}
			if rebuilding != "" {
				targets = append(targets, rebuilding)
			}
			if err := s.write(ctx, tx, targets, ids); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `DELETE FROM search_outbox WHERE id = ANY($1)`, rowIDs)
			return err
		})
		if err != nil || n < batchSize {
			return err
		}
	}
}

func (s *Service) newIndex(ctx context.Context, withAlias bool) (string, error) {
	name := fmt.Sprintf("%s-%d", s.Index, time.Now().UnixNano())
	def := indexDefinition()
	if withAlias {
		def["aliases"] = map[string]any{s.Index: map[string]any{}}
	}
	return name, s.do(ctx, "PUT", "/"+name, def, nil)
}

// Ensure 在索引不存在時建立，並把所有 issue 排入索引佇列。
func (s *Service) Ensure(ctx context.Context) error {
	return s.locked(ctx, func(tx pgx.Tx) error {
		err := s.do(ctx, "GET", "/_alias/"+s.Index, nil, nil)
		if err == nil || !isStatus(err, 404) {
			return err
		}
		if _, err := s.newIndex(ctx, true); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO search_outbox (issue_id) SELECT id FROM issues ORDER BY id`)
		return err
	})
}

// eachBatch 依 ID 順序分批走訪所有 issue。
func (s *Service) eachBatch(ctx context.Context, fn func(tx pgx.Tx, ids []int64) error) error {
	var last int64
	for {
		done := false
		if err := s.locked(ctx, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `SELECT id FROM issues WHERE id > $1 ORDER BY id LIMIT $2`, last, batchSize)
			if err != nil {
				return err
			}
			ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
			if err != nil {
				return err
			}
			if len(ids) == 0 {
				done = true
				return nil
			}
			last = ids[len(ids)-1]
			return fn(tx, ids)
		}); err != nil || done {
			return err
		}
	}
}

// Rebuild 建立新索引後切換別名；期間搜尋照常使用舊索引，變更同時寫入兩者。
func (s *Service) Rebuild(ctx context.Context) (err error) {
	var target string
	if err := s.locked(ctx, func(tx pgx.Tx) error {
		// 前次重建若中途當掉，先清掉它留下的索引
		if orphan, err := appState(ctx, tx, rebuildKey); err != nil {
			return err
		} else if orphan != "" {
			if err := s.do(ctx, "DELETE", "/"+orphan, nil, nil); err != nil && !isStatus(err, 404) {
				return err
			}
		}
		if target, err = s.newIndex(ctx, false); err != nil {
			return err
		}
		return setState(ctx, tx, rebuildKey, target)
	}); err != nil {
		return err
	}
	switched := false
	defer func() {
		if !switched {
			cleanup := context.WithoutCancel(ctx)
			_, _ = s.Pool.Exec(cleanup, `DELETE FROM app_state WHERE key=$1`, rebuildKey)
			_ = s.do(cleanup, "DELETE", "/"+target, nil, nil)
		}
	}()
	if err := s.eachBatch(ctx, func(tx pgx.Tx, ids []int64) error { return s.write(ctx, tx, []string{target}, ids) }); err != nil {
		return err
	}
	return s.locked(ctx, func(tx pgx.Tx) error {
		var old map[string]any
		if err := s.do(ctx, "GET", "/_alias/"+s.Index, nil, &old); err != nil && !isStatus(err, 404) {
			return err
		}
		actions := []any{map[string]any{"add": map[string]any{"index": target, "alias": s.Index}}}
		for name := range old {
			actions = append(actions, map[string]any{"remove_index": map[string]any{"index": name}})
		}
		if err := s.do(ctx, "POST", "/_aliases", map[string]any{"actions": actions}, nil); err != nil {
			return err
		}
		switched = true
		_, err := tx.Exec(ctx, `DELETE FROM app_state WHERE key=$1`, rebuildKey)
		return err
	})
}

// Check 比對索引與資料庫的版本，不一致者重新排入佇列。回傳不一致筆數。
func (s *Service) Check(ctx context.Context) (int, error) {
	mismatched := 0
	err := s.eachBatch(ctx, func(tx pgx.Tx, ids []int64) error {
		versions, err := intMap(ctx, tx, fmt.Sprintf(`SELECT id, version FROM issues WHERE id >= %d AND id <= %d`, ids[0], ids[len(ids)-1]))
		if err != nil {
			return err
		}
		texts := make([]string, len(ids))
		for i, id := range ids {
			texts[i] = strconv.FormatInt(id, 10)
		}
		var res struct {
			Docs []struct {
				ID      string `json:"_id"`
				Found   bool   `json:"found"`
				Version int64  `json:"_version"`
			} `json:"docs"`
		}
		if err := s.do(ctx, "POST", "/"+s.Index+"/_mget?_source=false", map[string]any{"ids": texts}, &res); err != nil {
			return err
		}
		var stale []int64
		for _, d := range res.Docs {
			id, _ := strconv.ParseInt(d.ID, 10, 64)
			if !d.Found || d.Version != versions[id] {
				stale = append(stale, id)
			}
		}
		if len(stale) > 0 {
			mismatched += len(stale)
			// 遞增版本號後重新索引：遺失文件的刪除標記會擋住相同版本號的寫入。
			// updated_at 不變；觸發器會寫入 outbox。
			_, err = tx.Exec(ctx, `UPDATE issues SET version = version WHERE id = ANY($1)`, stale)
		}
		return err
	})
	if err == nil {
		err = setState(ctx, s.Pool, "search_last_check", fmt.Sprintf("%s 不一致 %d 筆", time.Now().Format(time.RFC3339), mismatched))
	}
	return mismatched, err
}

type Status struct {
	Available  bool   `json:"available"`
	Issues     int    `json:"issues"`
	Documents  int    `json:"documents"`
	Pending    int    `json:"pending"`
	Rebuilding bool   `json:"rebuilding"`
	LastCheck  string `json:"lastCheck"`
}

func (s *Service) Status(ctx context.Context) (Status, error) {
	var st Status
	err := s.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM issues), (SELECT count(DISTINCT issue_id) FROM search_outbox),
		EXISTS(SELECT 1 FROM app_state WHERE key IN ($1, 'search_rebuild_requested'))`, rebuildKey).Scan(&st.Issues, &st.Pending, &st.Rebuilding)
	if err != nil {
		return st, err
	}
	if st.LastCheck, err = appState(ctx, s.Pool, "search_last_check"); err != nil {
		return st, err
	}
	var count struct {
		Count int `json:"count"`
	}
	if err := s.do(ctx, "GET", "/"+s.Index+"/_count", nil, &count); err == nil {
		st.Available, st.Documents = true, count.Count
	}
	return st, nil
}

// RequestRebuild 由 API 登記，worker 執行。
func (s *Service) RequestRebuild(ctx context.Context) error {
	return setState(ctx, s.Pool, "search_rebuild_requested", "1")
}

// RunRequested 執行管理員要求的重建。
func (s *Service) RunRequested(ctx context.Context) error {
	v, err := appState(ctx, s.Pool, "search_rebuild_requested")
	if err != nil || v == "" {
		return err
	}
	if err := s.Rebuild(ctx); err != nil {
		return err
	}
	_, err = s.Pool.Exec(ctx, `DELETE FROM app_state WHERE key='search_rebuild_requested'`)
	return err
}

// joinIDs 組成 SQL 的 ID 清單（僅數字）。
func joinIDs(ids []int64) string {
	var b strings.Builder
	b.WriteString("0")
	for _, id := range ids {
		b.WriteByte(',')
		b.WriteString(strconv.FormatInt(id, 10))
	}
	return b.String()
}
