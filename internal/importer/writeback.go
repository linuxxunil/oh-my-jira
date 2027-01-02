package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/linuxxunil/oh-my-jira/internal/hq"
	"github.com/linuxxunil/oh-my-jira/internal/workflow"
)

// 僅回寫模式：把本地修改寫到總部，從不修改本地內容以配合總部。
// 以匯入時保存的總部內容為基準逐欄比較：
// 只有本地改 → 寫入；兩邊改成相同 → 更新基準；兩邊改成不同 → 衝突，不寫入。

// Ops 是回寫的操作類型；正式環境只執行已登記為實測過的類型。
var Ops = []string{"create", "update", "comment", "transition"}

var errWritebackPaused = errors.New("writeback_paused")

// annotation 是回寫時加在內容開頭、標示原作者的一行；比較時忽略。
var annotation = regexp.MustCompile(`\A\[oh-my-jira [^\]\n]*\]\n?`)

const markerPrefix = "ohj-"

type target struct {
	id      int64
	key     string
	hqID    string
	notify  bool
	project int64
	projKey string
}

// values 是一張 issue 可回寫欄位的正規化表示（以總部的 ID 與帳號表示）。
type values map[string]string

var pushFields = []string{"summary", "description", "environment", "priority", "assignee", "labels", "duedate", "components", "fixVersions", "versions"}

const unmapped = "\x00"

func text(s string) string {
	// 總部可能修掉前後空白；不視為差異，避免每次都重寫
	return strings.TrimSpace(annotation.ReplaceAllString(strings.ReplaceAll(s, "\r\n", "\n"), ""))
}

func joined(list []string) string {
	list = slices.Clone(list)
	slices.Sort(list)
	return strings.Join(slices.Compact(list), "\x1f")
}

func split(s string) []string {
	if s == "" {
		return []string{}
	}
	return strings.Split(s, "\x1f")
}

func plainLabels(list []string) []string {
	return slices.DeleteFunc(cleanStrings(list), func(l string) bool { return strings.HasPrefix(l, markerPrefix) })
}

func remoteValues(f fields) values {
	ids := func(list []hq.Version) string {
		var out []string
		for _, v := range list {
			out = append(out, v.ID)
		}
		return joined(out)
	}
	var components []string
	for _, c := range f.Components {
		components = append(components, c.ID)
	}
	v := values{
		"summary": text(f.Summary), "description": text(f.Description), "environment": text(f.Environment),
		"labels": joined(plainLabels(f.Labels)), "duedate": f.Duedate,
		"components": joined(components), "fixVersions": ids(f.FixVersions), "versions": ids(f.Versions),
	}
	if f.Priority != nil {
		v["priority"] = f.Priority.ID
	}
	if f.Assignee != nil {
		v["assignee"] = strings.ToLower(f.Assignee.Name)
	}
	return v
}

type local struct {
	values     values
	status     string // 總部狀態 ID，空字串代表沒有對照
	statusID   int64
	resolution string
	typeHQ     string
	typeID     int64
	kind       string
	parentKey  string
	author     string
	created    time.Time
}

// refs 回傳 SQL 選出的總部 ID 清單；任何一項沒有總部對照時回傳 unmapped。
func (j *job) refs(ctx context.Context, sql string, args ...any) (string, error) {
	rows, err := j.Pool.Query(ctx, sql, args...)
	if err != nil {
		return "", err
	}
	list, err := pgx.CollectRows(rows, pgx.RowTo[*string])
	if err != nil {
		return "", err
	}
	var out []string
	for _, v := range list {
		if v == nil {
			return unmapped, nil
		}
		out = append(out, *v)
	}
	return joined(out), nil
}

func (j *job) local(ctx context.Context, id int64) (local, error) {
	var l local
	var summary, description, environment, duedate string
	var labels []string
	var priority, assignee *string
	err := j.Pool.QueryRow(ctx, `SELECT i.summary, i.description, i.environment, coalesce(i.duedate::text,''), i.labels,
			CASE WHEN i.priority_id IS NULL THEN '' ELSE p.hq_id END, CASE WHEN i.assignee_id IS NULL THEN '' ELSE u.hq_username::text END,
			coalesce(s.hq_id,''), i.status_id, coalesce(r.hq_id,''), coalesce(t.hq_id,''), t.id, t.kind,
			coalesce(parent.hq_key,''), coalesce(c.display_name,''), i.created_at
		FROM issues i JOIN statuses s ON s.id=i.status_id JOIN issue_types t ON t.id=i.type_id
		LEFT JOIN priorities p ON p.id=i.priority_id LEFT JOIN users u ON u.id=i.assignee_id LEFT JOIN users c ON c.id=i.creator_id
		LEFT JOIN resolutions r ON r.id=i.resolution_id LEFT JOIN issues parent ON parent.id=i.parent_id WHERE i.id=$1`, id).
		Scan(&summary, &description, &environment, &duedate, &labels, &priority, &assignee,
			&l.status, &l.statusID, &l.resolution, &l.typeHQ, &l.typeID, &l.kind, &l.parentKey, &l.author, &l.created)
	if err != nil {
		return l, err
	}
	opt := func(v *string) string {
		if v == nil {
			return unmapped
		}
		return strings.ToLower(*v)
	}
	l.values = values{"summary": text(summary), "description": text(description), "environment": text(environment), "duedate": duedate,
		"labels": joined(plainLabels(labels)), "priority": opt(priority), "assignee": opt(assignee)}
	if l.values["components"], err = j.refs(ctx, `SELECT c.hq_id FROM issue_components x JOIN components c ON c.id=x.component_id WHERE x.issue_id=$1`, id); err != nil {
		return l, err
	}
	for field, kind := range map[string]string{"fixVersions": "fix", "versions": "affects"} {
		if l.values[field], err = j.refs(ctx, `SELECT v.hq_id FROM issue_versions x JOIN versions v ON v.id=x.version_id WHERE x.issue_id=$1 AND x.kind=$2`, id, kind); err != nil {
			return l, err
		}
	}
	return l, nil
}

// payload 把正規化值轉成總部 API 的欄位內容。
func payload(field, value string) any {
	list := func() []map[string]string {
		out := []map[string]string{}
		for _, id := range split(value) {
			out = append(out, map[string]string{"id": id})
		}
		return out
	}
	switch field {
	case "priority":
		return map[string]string{"id": value}
	case "assignee":
		if value == "" {
			return map[string]any{"name": nil}
		}
		return map[string]string{"name": value}
	case "labels":
		return split(value)
	case "duedate":
		if value == "" {
			return nil
		}
	case "components", "fixVersions", "versions":
		return list()
	}
	return value
}

func (j *job) allowed(op string) string {
	switch {
	case j.run.Mode == "push_preview":
		return ""
	case j.Writer == nil:
		return "writeback_off"
	case j.Env == "prod" && !slices.Contains(j.VerifiedOps, op):
		return "op_unverified"
	}
	return ""
}

// stop 回報回寫是否必須立即停止。
func (j *job) stop(ctx context.Context) error {
	if j.run.Mode != "push" {
		return nil
	}
	var paused bool
	if err := j.Pool.QueryRow(ctx, `SELECT paused OR EXISTS(SELECT 1 FROM app_state WHERE key='writeback_hold') FROM hq_writeback`).Scan(&paused); err != nil {
		return err
	}
	if paused {
		return errWritebackPaused
	}
	return nil
}

func (j *job) pause(ctx context.Context, reason string) error {
	_, err := j.Pool.Exec(ctx, `UPDATE hq_writeback SET paused=true, reason=$1`, reason)
	if err == nil && j.Mail != nil && j.OpsEmail != "" {
		_ = j.Mail.Send(j.OpsEmail, "總部回寫已暫停", reason)
	}
	return errors.Join(err, errWritebackPaused)
}

func fatal(ctx context.Context, err error) bool {
	return errors.Is(err, hq.ErrUnauthorized) || errors.Is(err, errWritebackPaused) || errors.Is(err, errPaused) || ctx.Err() != nil
}

func (j *job) writeback(ctx context.Context) error {
	if j.run.Mode == "push" && j.Writer == nil {
		return errors.New("writeback_off")
	}
	if err := j.stop(ctx); err != nil {
		return err
	}
	for _, key := range j.run.Projects {
		var t target
		var enabled bool
		var notify *string
		err := j.Pool.QueryRow(ctx, `SELECT id, key, writeback AND writeback_env IS NOT DISTINCT FROM $2, writeback_notify FROM projects WHERE key=$1 AND hq_id IS NOT NULL`, key, j.Env).
			Scan(&t.project, &t.projKey, &enabled, &notify)
		if errors.Is(err, pgx.ErrNoRows) {
			j.note(ctx, "project", key, "failed", "尚未匯入此專案")
			continue
		}
		if err != nil {
			return err
		}
		if j.run.Mode == "push" && !enabled {
			j.note(ctx, "project", key, "skipped", "project_writeback_off")
			continue
		}
		t.notify = notify == nil || *notify != "suppress"
		if err := j.creates(ctx, t); err != nil {
			return err
		}
		rows, err := j.Pool.Query(ctx, `SELECT i.id, i.key, i.hq_id FROM issues i JOIN hq_base b ON b.issue_id=i.id
			WHERE i.project_id=$1 AND NOT i.ref_only AND NOT i.voided AND i.hq_id IS NOT NULL AND (
				EXISTS(SELECT 1 FROM changes c WHERE c.issue_id=i.id AND c.source='user')
				OR EXISTS(SELECT 1 FROM comments m WHERE m.issue_id=i.id AND m.hq_id IS NULL AND m.deleted_at IS NULL))
			ORDER BY i.id`, t.project)
		if err != nil {
			return err
		}
		type row struct {
			ID        int64
			Key, HQID string
		}
		list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[row])
		if err != nil {
			return err
		}
		for _, r := range list {
			if !j.inWindow() {
				_ = j.save(ctx, Summary{Counts: j.counts})
				return errPaused
			}
			if err := j.stop(ctx); err != nil {
				return err
			}
			t.id, t.key, t.hqID = r.ID, r.Key, r.HQID
			if err := j.push(ctx, t); err != nil {
				if fatal(ctx, err) {
					return err
				}
				j.note(ctx, "issue", t.key, "failed", err.Error())
			}
			if err := j.save(ctx, Summary{Counts: j.counts}); err != nil {
				return err
			}
		}
	}
	return j.save(ctx, Summary{Counts: j.counts})
}

type remote struct {
	raw hq.Issue
	f   fields
}

func (j *job) remote(ctx context.Context, key string) (remote, error) {
	var r remote
	var err error
	if r.raw, err = j.HQ.Issue(ctx, j.Token, key, "*all", false); err != nil {
		return r, err
	}
	raw, err := json.Marshal(r.raw.Fields)
	if err != nil {
		return r, err
	}
	return r, json.Unmarshal(raw, &r.f)
}

// rebase 只把指定欄位的基準換成總部目前內容，其他欄位的總部變更保持「尚未處理」。
func (j *job) rebase(ctx context.Context, id int64, r remote, names []string) error {
	part := map[string]json.RawMessage{}
	for _, n := range names {
		part[n] = r.raw.Fields[n]
		if part[n] == nil {
			part[n] = json.RawMessage("null")
		}
	}
	raw, err := json.Marshal(part)
	if err != nil {
		return err
	}
	_, err = j.Pool.Exec(ctx, `UPDATE hq_base SET data = data || $2::jsonb WHERE issue_id=$1`, id, raw)
	return err
}

// push 回寫一張已對照的 issue。
func (j *job) push(ctx context.Context, t target) error {
	var data []byte
	if err := j.Pool.QueryRow(ctx, `SELECT data FROM hq_base WHERE issue_id=$1`, t.id).Scan(&data); err != nil {
		return err
	}
	var base fields
	if err := json.Unmarshal(data, &base); err != nil {
		return err
	}
	l, err := j.local(ctx, t.id)
	if err != nil {
		return err
	}
	b := remoteValues(base)
	// 本地沒有任何待寫入的差異時不向總部發請求
	var dirty bool
	if err := j.Pool.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM statuses WHERE id=$2 AND hq_id=$3)
		OR EXISTS(SELECT 1 FROM comments WHERE issue_id=$1 AND hq_id IS NULL AND deleted_at IS NULL)`, t.id, l.statusID, base.Status.ID).Scan(&dirty); err != nil {
		return err
	}
	for _, field := range pushFields {
		dirty = dirty || l.values[field] != b[field]
	}
	if !dirty {
		j.count("issue").Unchanged++
		return nil
	}
	r, err := j.remote(ctx, t.key)
	if errors.Is(err, hq.ErrNotFound) || errors.Is(err, hq.ErrForbidden) {
		j.note(ctx, "issue", t.key, "failed", "hq_invisible")
		return nil
	}
	if err != nil {
		return err
	}
	if r.raw.ID != t.hqID {
		return errors.New("總部回傳的 issue 與對照不符")
	}
	if restricted(r.raw.Fields["security"]) {
		j.note(ctx, "issue", t.key, "skipped", "now_restricted")
		return nil
	}
	rv := remoteValues(r.f)
	var changed, same []string
	for _, field := range pushFields {
		switch lv := l.values[field]; {
		case lv == b[field]:
			if rv[field] != b[field] {
				j.note(ctx, "update", t.key, "skipped", "remote_changed:"+field)
			}
		case lv == unmapped || strings.Contains(lv, unmapped):
			j.note(ctx, "update", t.key, "failed", field+": 本地值在總部沒有對照")
		case lv == rv[field]:
			same = append(same, field)
		case rv[field] == b[field]:
			changed = append(changed, field)
		default:
			j.note(ctx, "update", t.key, "conflict", field)
		}
	}
	if j.run.Mode == "push" && len(same) > 0 {
		if err := j.rebase(ctx, t.id, r, same); err != nil {
			return err
		}
	}
	if err := j.update(ctx, t, l, r, changed); err != nil {
		return err
	}
	if err := j.pushStatus(ctx, t, l, base, r); err != nil {
		return err
	}
	return j.comments(ctx, t)
}

func (j *job) update(ctx context.Context, t target, l local, r remote, changed []string) error {
	if len(changed) == 0 {
		return nil
	}
	if why := j.allowed("update"); why != "" {
		j.note(ctx, "update", t.key, "skipped", why)
		return nil
	}
	if j.run.Mode == "push_preview" {
		for _, f := range changed {
			j.note(ctx, "update", t.key, "planned", f)
		}
		return nil
	}
	body := func(field string) any {
		switch field {
		case "labels": // 保留總部上的建立標記
			list := split(l.values[field])
			for _, x := range r.f.Labels {
				if strings.HasPrefix(x, markerPrefix) {
					list = append(list, x)
				}
			}
			return list
		case "description":
			return annotation.FindString(strings.ReplaceAll(r.f.Description, "\r\n", "\n")) + l.values[field]
		}
		return payload(field, l.values[field])
	}
	send := func(names []string) error {
		m := map[string]any{}
		for _, n := range names {
			m[n] = body(n)
		}
		return j.Writer.UpdateIssue(ctx, j.Token, t.key, m, t.notify)
	}
	var done []string
	var rejected *hq.Rejected
	err := send(changed)
	switch {
	case err == nil:
		done = changed
	case errors.As(err, &rejected) && len(changed) == 1:
		j.note(ctx, "update", t.key, "failed", changed[0]+": "+err.Error())
	case errors.As(err, &rejected):
		// 逐欄重送，讓沒有權限的欄位不影響其他欄位
		for _, f := range changed {
			if err := send([]string{f}); err != nil {
				if fatal(ctx, err) {
					return err
				}
				j.note(ctx, "update", t.key, "failed", f+": "+err.Error())
				continue
			}
			done = append(done, f)
		}
	default:
		return err // 結果不明時下次執行會重讀總部，相同值視為已寫入
	}
	if len(done) == 0 {
		return nil
	}
	after, err := j.remote(ctx, t.key)
	if err != nil {
		return err
	}
	for _, f := range done {
		j.note(ctx, "update", t.key, "done", f)
	}
	return j.rebase(ctx, t.id, after, done)
}

// pushStatus 透過總部可用的轉換把狀態推到本地狀態。
func (j *job) pushStatus(ctx context.Context, t target, l local, base fields, r remote) error {
	want, was, now := l.status, base.Status.ID, r.f.Status.ID
	var moved bool
	if err := j.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM statuses WHERE id=$1 AND hq_id=$2)`, l.statusID, was).Scan(&moved); err != nil {
		return err
	}
	switch {
	case moved:
		return nil
	case want == "":
		j.note(ctx, "status", t.key, "failed", "本地狀態在總部沒有對照")
		return nil
	case want == now:
		if j.run.Mode == "push" {
			return j.rebase(ctx, t.id, r, []string{"status", "resolution"})
		}
		return nil
	case now != was:
		j.note(ctx, "status", t.key, "conflict", "status")
		return nil
	}
	if why := j.allowed("transition"); why != "" {
		j.note(ctx, "status", t.key, "skipped", why)
		return nil
	}
	if j.run.Mode == "push_preview" {
		j.note(ctx, "status", t.key, "planned", "status")
		return nil
	}
	path, err := j.statusGraph(ctx, t.project, l.typeID)
	if err != nil {
		return err
	}
	visited := map[string]bool{}
	for {
		current, err := j.HQ.Transitions(ctx, j.Token, t.key)
		if err != nil {
			return err
		}
		at := current.Fields.Status
		if at.ID == want {
			break
		}
		next := want
		var chosen *hq.Transition
		for n := range current.Transitions {
			if current.Transitions[n].To.ID == want {
				chosen = &current.Transitions[n]
			}
		}
		if chosen == nil {
			next = nextHop(path, at.ID, want)
			for n := range current.Transitions {
				if next != "" && current.Transitions[n].To.ID == next {
					chosen = &current.Transitions[n]
				}
			}
		}
		if chosen == nil || visited[at.ID] {
			j.note(ctx, "status", t.key, "failed", "找不到可用的轉換，停在「"+at.Name+"」")
			return nil
		}
		visited[at.ID] = true
		send := map[string]any{}
		if _, ok := chosen.Fields["resolution"]; ok && l.resolution != "" {
			send["resolution"] = map[string]string{"id": l.resolution}
		}
		writeErr := j.Writer.Transition(ctx, j.Token, t.key, chosen.ID, send)
		if writeErr != nil && fatal(ctx, writeErr) {
			return writeErr
		}
		// 不論成敗都以總部實際狀態更新基準，避免下次誤判為衝突
		after, err := j.remote(ctx, t.key)
		if err != nil {
			return errors.Join(writeErr, err)
		}
		if err := j.rebase(ctx, t.id, after, []string{"status", "resolution"}); err != nil {
			return err
		}
		if writeErr != nil {
			j.note(ctx, "status", t.key, "failed", "停在「"+after.f.Status.Name+"」："+writeErr.Error())
			return nil
		}
	}
	after, err := j.remote(ctx, t.key)
	if err != nil {
		return err
	}
	j.note(ctx, "status", t.key, "done", "status")
	return j.rebase(ctx, t.id, after, []string{"status", "resolution"})
}

// statusGraph 由本地 workflow 取得「總部狀態 → 可到達的總部狀態」。
func (j *job) statusGraph(ctx context.Context, project, typeID int64) (map[string][]string, error) {
	_, d, err := workflow.For(ctx, j.Pool, project, typeID)
	if err != nil {
		return nil, err
	}
	rows, err := j.Pool.Query(ctx, `SELECT id, hq_id FROM statuses WHERE hq_id IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	ids := map[int64]string{}
	var id int64
	var hqID string
	if _, err := pgx.ForEachRow(rows, []any{&id, &hqID}, func() error { ids[id] = hqID; return nil }); err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, s := range d.Statuses {
		for _, t := range d.From(s) {
			if ids[s] != "" && ids[t.To] != "" {
				out[ids[s]] = append(out[ids[s]], ids[t.To])
			}
		}
	}
	return out, nil
}

// nextHop 回傳從 from 到 to 最短路徑的下一個狀態；沒有路徑時回傳空字串。
func nextHop(graph map[string][]string, from, to string) string {
	first := map[string]string{from: ""}
	for queue := []string{from}; len(queue) > 0; queue = queue[1:] {
		for _, next := range graph[queue[0]] {
			if _, seen := first[next]; seen {
				continue
			}
			first[next] = first[queue[0]]
			if queue[0] == from {
				first[next] = next
			}
			if next == to {
				return first[next]
			}
			queue = append(queue, next)
		}
	}
	return ""
}

func stamp(name string, at time.Time, location *time.Location) string {
	if location == nil {
		location = time.UTC
	}
	name = strings.NewReplacer("]", "）", "\n", " ", "[", "（").Replace(name)
	return fmt.Sprintf("[oh-my-jira %s，%s]\n", name, at.In(location).Format("2006-01-02 15:04"))
}

// comments 新增本地留言到總部。送出前比對總部現有留言，前次回應遺失時認領而不重送。
func (j *job) comments(ctx context.Context, t target) error {
	rows, err := j.Pool.Query(ctx, `SELECT m.id, m.body, coalesce(u.display_name,''), m.created_at FROM comments m
		LEFT JOIN users u ON u.id=m.author_id WHERE m.issue_id=$1 AND m.hq_id IS NULL AND m.deleted_at IS NULL ORDER BY m.id`, t.id)
	if err != nil {
		return err
	}
	type pending struct {
		ID     int64
		Body   string
		Author string
		At     time.Time
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[pending])
	if err != nil || len(list) == 0 {
		return err
	}
	if why := j.allowed("comment"); why != "" {
		j.note(ctx, "comment", t.key, "skipped", why)
		return nil
	}
	if j.run.Mode == "push_preview" {
		for range list {
			j.note(ctx, "comment", t.key, "planned", "comment")
		}
		return nil
	}
	existing, err := j.HQ.Comments(ctx, j.Token, t.key)
	if err != nil {
		return err
	}
	same := func(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n")) }
	for _, c := range list {
		body := stamp(c.Author, c.At, j.Location) + c.Body
		hqID := ""
		for _, e := range existing {
			if same(e.Body) != same(body) {
				continue
			}
			var used bool
			if err := j.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM comments WHERE hq_id=$1)`, e.ID).Scan(&used); err != nil {
				return err
			}
			if !used {
				hqID = e.ID
				break
			}
		}
		if hqID == "" {
			if hqID, err = j.Writer.AddComment(ctx, j.Token, t.key, body); err != nil {
				return err
			}
		}
		if _, err := j.Pool.Exec(ctx, `UPDATE comments SET hq_id=$2, pushed=true WHERE id=$1`, c.ID, hqID); err != nil {
			return err
		}
		j.note(ctx, "comment", t.key, "done", "comment")
	}
	return nil
}

// creates 在總部建立本地新增的 issue。
func (j *job) creates(ctx context.Context, t target) error {
	rows, err := j.Pool.Query(ctx, `SELECT i.id, i.key FROM issues i JOIN issue_types y ON y.id=i.type_id
		WHERE i.project_id=$1 AND i.hq_id IS NULL AND NOT i.ref_only AND NOT i.voided ORDER BY (y.kind='subtask'), i.id`, t.project)
	if err != nil {
		return err
	}
	type row struct {
		ID  int64
		Key string
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[row])
	if err != nil {
		return err
	}
	for _, n := range list {
		if !j.inWindow() {
			return errPaused
		}
		if err := j.stop(ctx); err != nil {
			return err
		}
		t.id, t.key = n.ID, n.Key
		if err := j.create(ctx, t); err != nil {
			if fatal(ctx, err) {
				return err
			}
			j.note(ctx, "create", t.key, "failed", err.Error())
		}
	}
	return nil
}

func (j *job) create(ctx context.Context, t target) error {
	if why := j.allowed("create"); why != "" {
		j.note(ctx, "create", t.key, "skipped", why)
		return nil
	}
	l, err := j.local(ctx, t.id)
	if err != nil {
		return err
	}
	switch {
	case l.typeHQ == "":
		j.note(ctx, "create", t.key, "failed", "議題類型在總部沒有對照")
		return nil
	case l.kind == "subtask" && l.parentKey == "":
		j.note(ctx, "create", t.key, "skipped", "父議題尚未建立到總部")
		return nil
	}
	body := map[string]any{"project": map[string]string{"key": t.projKey}, "issuetype": map[string]string{"id": l.typeHQ}}
	for _, f := range pushFields {
		v := l.values[f]
		if strings.Contains(v, unmapped) {
			j.note(ctx, "update", t.key, "failed", f+": 本地值在總部沒有對照")
			continue
		}
		if v != "" {
			body[f] = payload(f, v)
		}
	}
	if j.run.Mode == "push_preview" {
		j.note(ctx, "create", t.key, "planned", "create")
		return nil
	}
	if l.kind == "subtask" {
		body["parent"] = map[string]string{"key": l.parentKey}
	}
	body["description"] = stamp(l.author, l.created, j.Location) + l.values["description"]
	marker := fmt.Sprintf("%s%s-%d-%d", markerPrefix, j.Env, t.id, l.created.Unix())
	body["labels"] = append(split(l.values["labels"]), marker)

	var previous string
	err = j.Pool.QueryRow(ctx, `SELECT marker FROM hq_creates WHERE issue_id=$1`, t.id).Scan(&previous)
	if err == nil {
		// 前次結果未確認：只搜尋，絕不重送
		return j.adopt(ctx, t, previous)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	// 沒有送出紀錄也先搜尋：資料庫從備份還原後，紀錄可能比總部舊
	if found, err := j.search(ctx, t, marker); err != nil || len(found) > 0 {
		if err != nil {
			return err
		}
		return j.adopt(ctx, t, marker)
	}
	if _, err := j.Pool.Exec(ctx, `INSERT INTO hq_creates (issue_id, marker) VALUES ($1,$2)`, t.id, marker); err != nil {
		return err
	}
	hqID, key, err := j.Writer.CreateIssue(ctx, j.Token, body)
	var rejected *hq.Rejected
	switch {
	case errors.As(err, &rejected) || errors.Is(err, hq.ErrUnauthorized):
		// 確定沒有建立，之後可以重試
		if _, e := j.Pool.Exec(ctx, `DELETE FROM hq_creates WHERE issue_id=$1`, t.id); e != nil {
			return e
		}
		return err
	case err != nil:
		return j.adopt(ctx, t, marker)
	}
	return j.link(ctx, t, hqID, key)
}

func (j *job) search(ctx context.Context, t target, marker string) ([]hq.Issue, error) {
	page, err := j.HQ.Search(ctx, j.Token, fmt.Sprintf(`project in ("%s") AND labels = "%s"`, t.projKey, marker), 0, 2, "summary")
	return page.Issues, err
}

// adopt 以標記搜尋前次可能已建立的 issue。
func (j *job) adopt(ctx context.Context, t target, marker string) error {
	found, err := j.search(ctx, t, marker)
	if err != nil {
		return err
	}
	switch len(found) {
	case 0:
		j.note(ctx, "create", t.key, "conflict", "create_unconfirmed")
		return nil
	case 1:
		return j.link(ctx, t, found[0].ID, found[0].Key)
	}
	j.note(ctx, "create", t.key, "conflict", "create_duplicate")
	return j.pause(ctx, "偵測到總部重複建立："+t.key)
}

// link 建立本地 issue 與總部新編號的對照，再回寫其狀態與留言。
func (j *job) link(ctx context.Context, t target, hqID, key string) error {
	err := pgx.BeginFunc(ctx, j.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO issue_aliases (alias, issue_id) VALUES ($1,$2) ON CONFLICT (alias) DO NOTHING`, t.key, t.id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE issues SET key=$2, hq_key=$2, hq_id=$3 WHERE id=$1`, t.id, key, hqID); err != nil {
			return err
		}
		// 對照與基準同一交易寫入；基準先留空，下面讀到總部內容後補上
		_, err := tx.Exec(ctx, `INSERT INTO hq_base (issue_id, hq_updated, complete, data) VALUES ($1,'',false,'{}')
			ON CONFLICT (issue_id) DO NOTHING`, t.id)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM hq_creates WHERE issue_id=$1`, t.id)
		return err
	})
	if err != nil {
		return err
	}
	r, err := j.remote(ctx, key)
	if err != nil {
		// 讀取失敗時以本地值為基準，下次回寫仍會比對總部
		return fmt.Errorf("已建立 %s，但讀回失敗: %w", key, err)
	}
	data, err := json.Marshal(r.raw.Fields)
	if err != nil {
		return err
	}
	if _, err := j.Pool.Exec(ctx, `UPDATE hq_base SET data=$2 WHERE issue_id=$1`, t.id, data); err != nil {
		return err
	}
	j.note(ctx, "create", key, "done", t.key)
	t.key, t.hqID = key, hqID
	return j.push(ctx, t)
}
