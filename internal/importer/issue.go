package importer

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/linuxxunil/oh-my-jira/internal/hq"
	"github.com/linuxxunil/oh-my-jira/internal/issue"
)

type hqAttachment struct {
	ID       string   `json:"id"`
	Filename string   `json:"filename"`
	Author   *hq.User `json:"author"`
	Created  string   `json:"created"`
	Size     int64    `json:"size"`
	Content  string   `json:"content"`
}

type hqRef struct {
	Key    string `json:"key"`
	Fields struct {
		Summary   string       `json:"summary"`
		Status    hq.Status    `json:"status"`
		IssueType hq.IssueType `json:"issuetype"`
	} `json:"fields"`
}

type hqLink struct {
	ID      string      `json:"id"`
	Type    hq.LinkType `json:"type"`
	Inward  *hqRef      `json:"inwardIssue"`
	Outward *hqRef      `json:"outwardIssue"`
}

// fields 是 issue 欄位中本系統認得的部分。
type fields struct {
	Summary     string       `json:"summary"`
	Description string       `json:"description"`
	Environment string       `json:"environment"`
	IssueType   hq.IssueType `json:"issuetype"`
	Project     struct {
		ID  string `json:"id"`
		Key string `json:"key"`
	} `json:"project"`
	Status      hq.Status      `json:"status"`
	Resolution  *hq.Named      `json:"resolution"`
	Priority    *hq.Named      `json:"priority"`
	Assignee    *hq.User       `json:"assignee"`
	Reporter    *hq.User       `json:"reporter"`
	Creator     *hq.User       `json:"creator"`
	Labels      []string       `json:"labels"`
	Components  []hq.Named     `json:"components"`
	FixVersions []hq.Version   `json:"fixVersions"`
	Versions    []hq.Version   `json:"versions"`
	Duedate     string         `json:"duedate"`
	Estimate    *int           `json:"timeoriginalestimate"`
	Remaining   *int           `json:"timeestimate"`
	Spent       *int           `json:"timespent"`
	Created     string         `json:"created"`
	Updated     string         `json:"updated"`
	Resolved    string         `json:"resolutiondate"`
	Parent      *hqRef         `json:"parent"`
	Links       []hqLink       `json:"issuelinks"`
	Attachments []hqAttachment `json:"attachment"`
	Comment     struct {
		Comments []hq.Comment `json:"comments"`
		Total    int          `json:"total"`
	} `json:"comment"`
	Worklog struct {
		Worklogs []hq.Worklog `json:"worklogs"`
		Total    int          `json:"total"`
	} `json:"worklog"`
}

func restricted(raw json.RawMessage) bool { return len(raw) > 0 && string(raw) != "null" }

// source 是一張 issue 在總部的完整內容。
type source struct {
	raw      hq.Issue
	f        fields
	comments []hq.Comment
	worklogs []hq.Worklog
	remote   []hq.RemoteLink
}

func (j *job) read(ctx context.Context, key string) (source, error) {
	var src source
	var err error
	if src.raw, err = j.HQ.Issue(ctx, j.Token, key, "*all", true); err != nil {
		return src, err
	}
	raw, err := json.Marshal(src.raw.Fields)
	if err != nil {
		return src, err
	}
	if err := json.Unmarshal(raw, &src.f); err != nil {
		return src, fmt.Errorf("欄位格式不符: %w", err)
	}
	src.comments, src.worklogs = src.f.Comment.Comments, src.f.Worklog.Worklogs
	if src.f.Comment.Total > len(src.comments) {
		if src.comments, err = j.HQ.Comments(ctx, j.Token, key); err != nil {
			return src, err
		}
	}
	if src.f.Worklog.Total > len(src.worklogs) {
		if src.worklogs, err = j.HQ.Worklogs(ctx, j.Token, key); err != nil {
			return src, err
		}
	}
	src.remote, err = j.HQ.RemoteLinks(ctx, j.Token, key)
	return src, err
}

// existing 找出總部 issue 在本地的對應列。
func (j *job) existing(ctx context.Context, hqID, key string) (id int64, refOnly bool, err error) {
	err = j.Pool.QueryRow(ctx, `SELECT id, ref_only FROM issues WHERE hq_id=$1 OR hq_key=$2 ORDER BY (hq_id=$1) DESC NULLS LAST LIMIT 1`, hqID, key).Scan(&id, &refOnly)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	return id, refOnly, err
}

// issue 匯入一張搜尋結果中的 issue。
func (j *job) issue(ctx context.Context, found hq.Issue) error {
	var updated string
	if err := decode(found.Fields["updated"], &updated); err != nil {
		return err
	}
	id, refOnly, err := j.existing(ctx, found.ID, found.Key)
	if err != nil {
		return err
	}
	if restricted(found.Fields["security"]) {
		reason := "restricted"
		if id != 0 && !refOnly {
			reason = "now_restricted" // 先前已匯入，保留本地資料供人判斷
		}
		j.note(ctx, "issue", found.Key, "skipped", reason)
		return nil
	}
	if id != 0 && !refOnly {
		var same, edited bool
		err := j.Pool.QueryRow(ctx, `SELECT
			EXISTS(SELECT 1 FROM hq_base WHERE issue_id=$1 AND complete AND hq_updated=$2),
			EXISTS(SELECT 1 FROM changes WHERE issue_id=$1 AND source='user')`, id, updated).Scan(&same, &edited)
		if err != nil {
			return err
		}
		if same {
			j.count("issue").Unchanged++
			return nil
		}
		if edited && j.run.Mode != "merge" {
			j.note(ctx, "issue", found.Key, "skipped", "local_changes")
			return nil
		}
	}
	src, err := j.read(ctx, found.Key)
	if err != nil {
		return err
	}
	if restricted(src.raw.Fields["security"]) {
		j.note(ctx, "issue", found.Key, "skipped", "restricted")
		return nil
	}
	if id == 0 {
		// 回寫建立中、尚未確認的 issue 由回寫認領，不另外匯入成第二份
		var pending bool
		if err := j.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM hq_creates WHERE marker=ANY($1))`, src.f.Labels).Scan(&pending); err != nil {
			return err
		}
		if pending {
			j.note(ctx, "issue", found.Key, "skipped", "create_unconfirmed")
			return nil
		}
	}
	project, ok := j.meta.projects[src.f.Project.Key]
	if !ok {
		return fmt.Errorf("專案 %s 未能建立", src.f.Project.Key)
	}
	complete := true
	edited, merged, moved := false, false, false
	var next map[string]json.RawMessage
	var baseData []byte
	var parents [2][3]*int64
	if j.run.Mode == "merge" && id != 0 && !refOnly {
		// 父子關係的對象可能需要建立唯讀參照，在交易外先找好
		if err := j.Pool.QueryRow(ctx, `SELECT data FROM hq_base WHERE issue_id=$1`, id).Scan(&baseData); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if baseData != nil {
			base := source{raw: hq.Issue{ID: src.raw.ID, Key: src.raw.Key}}
			if err := errors.Join(json.Unmarshal(baseData, &base.raw.Fields), json.Unmarshal(baseData, &base.f)); err != nil {
				return err
			}
			if parents[0], err = j.parentTargets(ctx, id, base); err != nil {
				return err
			}
			if parents[1], err = j.parentTargets(ctx, id, src); err != nil {
				return err
			}
		}
	}
	err = pgx.BeginFunc(ctx, j.Pool, func(tx pgx.Tx) error {
		if id != 0 && !refOnly {
			// 讀取總部期間使用者可能改了這張：鎖住後再確認一次
			if _, err := tx.Exec(ctx, `SELECT 1 FROM issues WHERE id=$1 FOR UPDATE`, id); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM changes WHERE issue_id=$1 AND source='user')`, id).Scan(&edited); err != nil {
				return err
			}
			if edited {
				if j.run.Mode != "merge" || baseData == nil {
					return nil
				}
				// 總部搬移（換編號或專案）無法逐欄合併，留給人工處理且不推進基準
				if err := tx.QueryRow(ctx, `SELECT hq_key<>$2 FROM issues WHERE id=$1`, id, src.raw.Key).Scan(&moved); err != nil || moved {
					return err
				}
				if next, err = j.threeWay(ctx, tx, id, project, src, baseData, parents); err != nil {
					return err
				}
				merged = true
				return j.writeChildren(ctx, tx, id, src)
			}
		}
		if id, err = j.writeIssue(ctx, tx, id, project, src); err != nil {
			return err
		}
		return j.writeChildren(ctx, tx, id, src)
	})
	if err != nil {
		return err
	}
	if edited && !merged {
		reason := "local_changes"
		if moved {
			reason = "moved"
		}
		j.note(ctx, "issue", found.Key, "skipped", reason)
		return nil
	}
	// 以下需要額外讀取總部，逐項處理；任何一項失敗時下次重跑會再試
	relate := j.relations
	if merged {
		relate = j.links // 父子關係已在三方合併處理
	}
	if err := relate(ctx, id, src); err != nil {
		if errors.Is(err, hq.ErrUnauthorized) || ctx.Err() != nil {
			return err
		}
		j.note(ctx, "relation", src.raw.Key, "failed", err.Error())
		complete = false
	}
	for _, a := range src.f.Attachments {
		if err := j.attachment(ctx, id, a); err != nil {
			if errors.Is(err, hq.ErrUnauthorized) || ctx.Err() != nil {
				return err
			}
			j.note(ctx, "attachment", src.raw.Key, "failed", a.Filename+": "+err.Error())
			complete = false
		}
	}
	if !merged {
		next = src.raw.Fields
		// 整張覆寫後先前的衝突不再存在
		if _, err := j.Pool.Exec(ctx, `DELETE FROM hq_conflicts WHERE issue_id=$1`, id); err != nil {
			return err
		}
	}
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	// 子資料寫入後更新 issue 一次，讓搜尋索引重建時包含留言
	if _, err := j.Pool.Exec(ctx, `UPDATE issues SET rank=rank WHERE id=$1`, id); err != nil {
		return err
	}
	if _, err := j.Pool.Exec(ctx, `INSERT INTO hq_base (issue_id, hq_updated, complete, data) VALUES ($1,$2,$3,$4)
		ON CONFLICT (issue_id) DO UPDATE SET hq_updated=$2, complete=$3, data=$4, imported_at=now()`, id, updated, complete, data); err != nil {
		return err
	}
	j.count("issue").OK++
	return nil
}

func optionalTime(s string) (*time.Time, error) {
	if s == "" {
		return nil, nil
	}
	t, err := parseTime(s)
	return &t, err
}

func (j *job) writeIssue(ctx context.Context, tx pgx.Tx, id, project int64, src source) (int64, error) {
	f := src.f
	typeID, err := j.issueType(ctx, project, f.IssueType)
	if err != nil {
		return 0, err
	}
	status, err := j.status(ctx, f.Status)
	if err != nil {
		return 0, err
	}
	var resolution, priority *int64
	if f.Resolution != nil {
		v, err := j.resolution(ctx, *f.Resolution)
		if err != nil {
			return 0, err
		}
		resolution = &v
	}
	if f.Priority != nil {
		v, err := j.priority(ctx, *f.Priority, 100)
		if err != nil {
			return 0, err
		}
		priority = &v
	}
	var people [3]*int64
	for n, u := range []*hq.User{f.Assignee, f.Reporter, f.Creator} {
		if people[n], err = j.user(ctx, u); err != nil {
			return 0, err
		}
	}
	created, err := parseTime(f.Created)
	if err != nil {
		return 0, err
	}
	updated, err := parseTime(f.Updated)
	if err != nil {
		return 0, err
	}
	resolved, err := optionalTime(f.Resolved)
	if err != nil {
		return 0, err
	}
	custom, err := j.customValues(ctx, project, src.raw.Fields)
	if err != nil {
		return 0, err
	}
	spent := 0
	if f.Spent != nil {
		spent = *f.Spent
	}
	args := []any{project, typeID, src.raw.Key, f.Summary, f.Description, f.Environment, status, resolution, priority,
		people[0], people[1], people[2], cleanStrings(f.Labels), date(f.Duedate), f.Estimate, f.Remaining, spent, custom,
		src.raw.ID, created, updated, resolved}
	if id == 0 {
		err = tx.QueryRow(ctx, `INSERT INTO issues (project_id, type_id, key, summary, description, environment, status_id, resolution_id, priority_id,
			assignee_id, reporter_id, creator_id, labels, duedate, original_estimate, remaining_estimate, time_spent, custom, hq_id, hq_key,
			created_at, updated_at, resolved_at)
			VALUES ($1,$2,$3::text,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14::text::date,$15,$16,$17,$18,$19,$3::text,$20,$21,$22) RETURNING id`, args...).Scan(&id)
	} else {
		// 總部移動過 issue 時保留舊編號為別名
		if _, err = tx.Exec(ctx, `INSERT INTO issue_aliases (alias, issue_id) SELECT key, id FROM issues WHERE id=$1 AND key<>$2
			ON CONFLICT (alias) DO NOTHING`, id, src.raw.Key); err != nil {
			return 0, err
		}
		_, err = tx.Exec(ctx, `UPDATE issues SET project_id=$1, type_id=$2, key=$3::text, summary=$4, description=$5, environment=$6, status_id=$7,
			resolution_id=$8, priority_id=$9, assignee_id=$10, reporter_id=$11, creator_id=$12, labels=$13, duedate=$14::text::date,
			original_estimate=$15, remaining_estimate=$16, time_spent=$17, custom=$18, hq_id=$19, hq_key=$3::text, created_at=$20, updated_at=$21,
			resolved_at=$22, ref_only=false, restricted=false WHERE id=$23`, append(args, id)...)
	}
	if err != nil {
		return 0, err
	}
	var components, fix, affects []int64
	for _, c := range f.Components {
		v, err := j.component(ctx, project, c)
		if err != nil {
			return 0, err
		}
		components = append(components, v)
	}
	for _, list := range []struct {
		in  []hq.Version
		out *[]int64
	}{{f.FixVersions, &fix}, {f.Versions, &affects}} {
		for _, v := range list.in {
			local, err := j.version(ctx, project, v, 0)
			if err != nil {
				return 0, err
			}
			*list.out = append(*list.out, local)
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM issue_components WHERE issue_id=$1`, id); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM issue_versions WHERE issue_id=$1`, id); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO issue_components SELECT DISTINCT $1::bigint, unnest($2::bigint[])`, id, components); err != nil {
		return 0, err
	}
	for kind, ids := range map[string][]int64{"fix": fix, "affects": affects} {
		if _, err := tx.Exec(ctx, `INSERT INTO issue_versions SELECT DISTINCT $1::bigint, unnest($2::bigint[]), $3::text`, id, ids, kind); err != nil {
			return 0, err
		}
	}
	return id, nil
}

// customValues 把總部自訂欄位值轉成本地格式。
func (j *job) customValues(ctx context.Context, project int64, raw map[string]json.RawMessage) (map[string]any, error) {
	out := map[string]any{}
	type option struct {
		Value string `json:"value"`
		Child *struct {
			Value string `json:"value"`
		} `json:"child"`
	}
	for hqID, field := range j.meta.custom {
		value := raw[hqID]
		if !restricted(value) {
			continue
		}
		var v any
		var err error
		switch field.kind {
		case "text", "textarea", "date":
			var s string
			err = json.Unmarshal(value, &s)
			v = s
		case "number":
			var n float64
			err = json.Unmarshal(value, &n)
			v = n
		case "labels":
			var list []string
			err = json.Unmarshal(value, &list)
			v = cleanStrings(list)
		case "select":
			var o option
			err = json.Unmarshal(value, &o)
			v = o.Value
			if err == nil {
				err = j.addOption(ctx, field.id, o.Value, "")
			}
		case "multiselect":
			var list []option
			err = json.Unmarshal(value, &list)
			values := []string{}
			for _, o := range list {
				values = append(values, o.Value)
				if err == nil {
					err = j.addOption(ctx, field.id, o.Value, "")
				}
			}
			v = values
		case "cascade":
			var o option
			err = json.Unmarshal(value, &o)
			c := map[string]string{"parent": o.Value}
			if o.Child != nil {
				c["child"] = o.Child.Value
			}
			v = c
			if err == nil {
				err = j.addOption(ctx, field.id, o.Value, c["child"])
			}
		case "user":
			var u hq.User
			if err = json.Unmarshal(value, &u); err == nil {
				var id *int64
				if id, err = j.user(ctx, &u); id != nil {
					v = *id
				}
			}
		case "version":
			var ver hq.Version
			if err = json.Unmarshal(value, &ver); err == nil {
				v, err = j.version(ctx, project, ver, 0)
			}
		default: // 不支援的類型原樣保存，唯讀
			var s string
			if json.Unmarshal(value, &s) != nil {
				s = canonical(value)
			}
			v = s
		}
		if err != nil {
			return nil, fmt.Errorf("欄位 %s: %w", hqID, err)
		}
		if v != nil {
			out[fmt.Sprint(field.id)] = v
		}
	}
	return out, nil
}

// addOption 把匯入時看到的選項加入欄位定義。
func (j *job) addOption(ctx context.Context, field int64, value, child string) error {
	return pgx.BeginFunc(ctx, j.Pool, func(tx pgx.Tx) error {
		var options []issue.Option
		if err := tx.QueryRow(ctx, `SELECT options FROM custom_fields WHERE id=$1 FOR UPDATE`, field).Scan(&options); err != nil {
			return err
		}
		at, changed := -1, false
		for i := range options {
			if options[i].Value == value {
				at = i
			}
		}
		if at < 0 {
			options = append(options, issue.Option{Value: value})
			at, changed = len(options)-1, true
		}
		if child != "" {
			found := false
			for _, c := range options[at].Children {
				found = found || c == child
			}
			if !found {
				options[at].Children = append(options[at].Children, child)
				changed = true
			}
		}
		if !changed {
			return nil
		}
		raw, err := json.Marshal(options)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE custom_fields SET options=$2 WHERE id=$1`, field, raw)
		return err
	})
}

// writeChildren 寫入留言、工時、遠端連結與變更歷史。限定可見度的內容不保存。
func (j *job) writeChildren(ctx context.Context, tx pgx.Tx, id int64, src source) error {
	for _, c := range src.comments {
		if restricted(c.Visibility) {
			j.note(ctx, "comment", src.raw.Key, "skipped", "restricted")
			continue
		}
		author, err := j.user(ctx, c.Author)
		if err != nil {
			return err
		}
		created, err := parseTime(c.Created)
		if err != nil {
			return err
		}
		updated, err := parseTime(c.Updated)
		if err != nil {
			updated = created
		}
		var comment int64
		var pushed bool
		if err := tx.QueryRow(ctx, `INSERT INTO comments (issue_id, author_id, body, created_at, updated_at, hq_id) VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (hq_id) WHERE hq_id IS NOT NULL DO UPDATE SET hq_id=EXCLUDED.hq_id RETURNING id, pushed`,
			id, author, c.Body, created, updated, c.ID).Scan(&comment, &pushed); err != nil {
			return err
		}
		// 本地推上總部的留言以本地為準；匯入的留言在本地改過就保留
		if !pushed {
			kept, err := mergeHQ(ctx, tx, "comments", comment, map[string]any{"body": c.Body})
			if err != nil {
				return err
			}
			if !kept {
				if _, err := tx.Exec(ctx, `UPDATE comments SET updated_at=$2 WHERE id=$1`, comment, updated); err != nil {
					return err
				}
			}
		}
		j.count("comment").OK++
	}
	for _, w := range src.worklogs {
		if restricted(w.Visibility) {
			j.note(ctx, "worklog", src.raw.Key, "skipped", "restricted")
			continue
		}
		if w.Seconds <= 0 {
			continue
		}
		author, err := j.user(ctx, w.Author)
		if err != nil {
			return err
		}
		started, err := parseTime(w.Started)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO worklogs (issue_id, author_id, seconds, started_at, comment, hq_id) VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (hq_id) WHERE hq_id IS NOT NULL DO UPDATE SET seconds=$3, started_at=$4, comment=$5`, id, author, w.Seconds, started, w.Comment, w.ID); err != nil {
			return err
		}
		j.count("worklog").OK++
	}
	for _, r := range src.remote {
		title := r.Object.Title
		if title == "" {
			title = r.Object.URL
		}
		if _, err := tx.Exec(ctx, `INSERT INTO remote_links (issue_id, url, title, hq_id) VALUES ($1,$2,$3,$4)
			ON CONFLICT (issue_id, hq_id) WHERE hq_id IS NOT NULL DO UPDATE SET url=$2, title=$3`, id, r.Object.URL, title, fmt.Sprint(r.ID)); err != nil {
			return err
		}
		j.count("remoteLink").OK++
	}
	for _, h := range src.raw.Changelog.Histories {
		items := []issue.Item{}
		for _, i := range h.Items {
			if !strings.EqualFold(i.Field, "comment") {
				items = append(items, issue.Item{Field: i.Field, FromText: i.FromString, ToText: i.ToString})
			}
		}
		if len(items) == 0 {
			continue
		}
		author, err := j.user(ctx, h.Author)
		if err != nil {
			return err
		}
		at, err := parseTime(h.Created)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(items)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO changes (issue_id, actor_id, source, at, items, hq_id) VALUES ($1,$2,'import',$3,$4,$5)
			ON CONFLICT (issue_id, hq_id) WHERE hq_id IS NOT NULL DO NOTHING`, id, author, at, raw, h.ID); err != nil {
			return err
		}
	}
	return nil
}

// reference 找出關係對象的本地 issue；不在本地時建立唯讀參照。
// 總部拒絕讀取或帶安全層級者只保存編號。
func (j *job) reference(ctx context.Context, key string) (int64, error) {
	var id int64
	err := j.Pool.QueryRow(ctx, `SELECT id FROM issues WHERE hq_key=$1 UNION ALL SELECT issue_id FROM issue_aliases WHERE alias=$1 LIMIT 1`, key).Scan(&id)
	if !errors.Is(err, pgx.ErrNoRows) {
		return id, err
	}
	i, err := j.HQ.Issue(ctx, j.Token, key, "summary,status,issuetype,project,security", false)
	hidden := errors.Is(err, hq.ErrNotFound) || errors.Is(err, hq.ErrForbidden) || (err == nil && restricted(i.Fields["security"]))
	if err != nil && !hidden {
		return 0, err
	}
	projectKeyOf, _, ok := strings.Cut(key, "-")
	if !ok || !projectKey.MatchString(projectKeyOf) {
		return 0, fmt.Errorf("無法辨識的編號 %q", key)
	}
	var summary string
	var status hq.Status
	issueType := hq.IssueType{ID: "restricted", Name: "受限"}
	var hqID *string
	if !hidden {
		if err := errors.Join(decode(i.Fields["summary"], &summary), decode(i.Fields["status"], &status), decode(i.Fields["issuetype"], &issueType)); err != nil {
			return 0, err
		}
		hqID = &i.ID
	}
	project, ok := j.meta.projects[projectKeyOf]
	if !ok {
		// 範圍外的專案只建立外殼（沒有成員，一般使用者看不到內容）
		if err := j.Pool.QueryRow(ctx, `INSERT INTO projects (key, name) VALUES ($1,$1) ON CONFLICT (key) DO UPDATE SET key=$1 RETURNING id`,
			projectKeyOf).Scan(&project); err != nil {
			return 0, err
		}
		j.meta.projects[projectKeyOf] = project
	}
	typeID, err := j.issueType(ctx, project, issueType)
	if err != nil {
		return 0, err
	}
	statusID := int64(1)
	if !hidden {
		if statusID, err = j.status(ctx, status); err != nil {
			return 0, err
		}
	}
	err = j.Pool.QueryRow(ctx, `INSERT INTO issues (project_id, type_id, key, summary, status_id, hq_id, hq_key, ref_only, restricted)
		VALUES ($1,$2,$3::text,$4,$5,$6,$3::text,true,$7) RETURNING id`, project, typeID, key, summary, statusID, hqID, hidden).Scan(&id)
	if err == nil {
		j.count("reference").OK++
	}
	return id, err
}

// keyOf 取出父層欄位值中的編號（字串或含 key 的物件）。
func keyOf(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var o struct {
		Key  string `json:"key"`
		Data struct {
			Key string `json:"key"`
		} `json:"data"`
	}
	_ = json.Unmarshal(raw, &o)
	if o.Key != "" {
		return o.Key
	}
	return o.Data.Key
}

// parentTargets 找出 src 指向的父子關係對象（順序同 parentColumns）。
func (j *job) parentTargets(ctx context.Context, id int64, src source) ([3]*int64, error) {
	parents := map[string]string{}
	if src.f.Parent != nil {
		parents["parent_id"] = src.f.Parent.Key
	}
	for column, field := range map[string]string{"epic_id": j.meta.epicLink, "parent_link_id": j.meta.parentLink} {
		if field != "" && restricted(src.raw.Fields[field]) {
			parents[column] = keyOf(src.raw.Fields[field])
		}
	}
	var targets [3]*int64
	for n, column := range parentColumns {
		if key := parents[column]; key != "" {
			target, err := j.reference(ctx, key)
			if err != nil {
				return targets, err
			}
			if target != id {
				targets[n] = &target
			}
		}
	}
	return targets, nil
}

// relations 設定父子關係與 issue 連結。
func (j *job) relations(ctx context.Context, id int64, src source) error {
	targets, err := j.parentTargets(ctx, id, src)
	if err != nil {
		return err
	}
	if _, err := j.Pool.Exec(ctx, `UPDATE issues SET parent_id=$2, epic_id=$3, parent_link_id=$4 WHERE id=$1`, id, targets[0], targets[1], targets[2]); err != nil {
		return err
	}
	return j.links(ctx, id, src)
}

// links 建立尚未匯入的 issue 連結。
func (j *job) links(ctx context.Context, id int64, src source) error {
	for _, l := range src.f.Links {
		var exists bool
		if err := j.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM issue_links WHERE hq_id=$1)`, l.ID).Scan(&exists); err != nil {
			return err
		}
		other, outward := l.Outward, true
		if other == nil {
			other, outward = l.Inward, false
		}
		if exists || other == nil {
			continue
		}
		target, err := j.reference(ctx, other.Key)
		if err != nil {
			return err
		}
		if target == id {
			continue
		}
		typeID, err := j.linkType(ctx, l.Type)
		if err != nil {
			return err
		}
		from, to := id, target
		if !outward {
			from, to = target, id
		}
		if _, err := j.Pool.Exec(ctx, `INSERT INTO issue_links (type_id, source_id, target_id, hq_id) VALUES ($1,$2,$3,$4)
			ON CONFLICT DO NOTHING`, typeID, from, to, l.ID); err != nil {
			return err
		}
		j.count("link").OK++
	}
	return nil
}

// attachment 下載尚未保存的附件。
func (j *job) attachment(ctx context.Context, id int64, a hqAttachment) error {
	var exists bool
	if err := j.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM attachments WHERE hq_id=$1)`, a.ID).Scan(&exists); err != nil || exists {
		return err
	}
	if a.Size > issue.MaxAttachment {
		return errors.New("超過附件大小上限")
	}
	author, err := j.user(ctx, a.Author)
	if err != nil {
		return err
	}
	created, err := parseTime(a.Created)
	if err != nil {
		return err
	}
	name := make([]byte, 16)
	if _, err := rand.Read(name); err != nil {
		return err
	}
	rel := filepath.Join(time.Now().Format("2006/01"), hex.EncodeToString(name))
	full := filepath.Join(j.Files, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		return err
	}
	keep := false
	defer func() {
		if !keep {
			os.Remove(full)
		}
	}()
	var size int64
	var mime string
	err = j.HQ.Download(ctx, j.Token, a.Content, func(r io.Reader) error {
		f, err := os.OpenFile(full, os.O_CREATE|os.O_TRUNC|os.O_RDWR, 0o640)
		if err != nil {
			return err
		}
		defer f.Close()
		if size, err = io.Copy(f, io.LimitReader(r, issue.MaxAttachment+1)); err != nil {
			return err
		}
		head := make([]byte, 512)
		n, _ := f.ReadAt(head, 0)
		mime = http.DetectContentType(head[:n])
		return f.Sync()
	})
	if err != nil {
		return err
	}
	if size != a.Size {
		return fmt.Errorf("大小不符（應為 %d，實得 %d）", a.Size, size)
	}
	filename := filepath.Base(strings.ReplaceAll(a.Filename, "\\", "/"))
	if !utf8.ValidString(filename) || filename == "." || filename == "/" {
		filename = "attachment-" + a.ID
	}
	if _, err := j.Pool.Exec(ctx, `INSERT INTO attachments (issue_id, author_id, filename, size, mime, path, created_at, hq_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, id, author, filename, size, mime, rel, created, a.ID); err != nil {
		return err
	}
	keep = true
	j.count("attachment").OK++
	return nil
}
