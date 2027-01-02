package importer

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/linuxxunil/oh-my-jira/internal/hq"
	"github.com/linuxxunil/oh-my-jira/internal/store"
)

const (
	epicLinkField   = "com.pyxis.greenhopper.jira:gh-epic-link"
	parentLinkField = "com.atlassian.jpo:jpo-custom-field-parent"
)

// 由看板功能處理、不當成一般自訂欄位的類型
var agileFields = map[string]bool{
	"com.pyxis.greenhopper.jira:gh-sprint":      true,
	"com.pyxis.greenhopper.jira:gh-lexo-rank":   true,
	"com.pyxis.greenhopper.jira:gh-epic-status": true,
	"com.pyxis.greenhopper.jira:gh-epic-color":  true,
}

var fieldTypes = map[string]string{
	"textfield": "text", "url": "text", "textarea": "textarea", "float": "number", "datepicker": "date",
	"select": "select", "radiobuttons": "select", "multiselect": "multiselect", "multicheckboxes": "multiselect",
	"cascadingselect": "cascade", "userpicker": "user", "labels": "labels", "version": "version",
}

type customField struct {
	id   int64
	kind string
}

type metadata struct {
	projects    map[string]int64 // 總部專案 key → 本地 ID
	custom      map[string]customField
	epicLink    string
	parentLink  string
	priorities  map[string]int64
	resolutions map[string]int64
	statuses    map[string]int64
	users       map[string]int64
}

type stmt struct {
	sql  string
	args []any
}

func q(sql string, args ...any) stmt { return stmt{sql, args} }

// firstID 依序執行，回傳第一個有結果者：依總部 ID 找 → 認領同名且未對應的資料列 → 新增。
func firstID(ctx context.Context, db store.DBTX, steps ...stmt) (int64, error) {
	var id int64
	err := pgx.ErrNoRows
	for _, s := range steps {
		if err = db.QueryRow(ctx, s.sql, s.args...).Scan(&id); !errors.Is(err, pgx.ErrNoRows) {
			break
		}
	}
	return id, err
}

func category(key string) string {
	switch key {
	case "done":
		return "done"
	case "indeterminate":
		return "doing"
	}
	return "todo"
}

func (j *job) status(ctx context.Context, s hq.Status) (int64, error) {
	if id, ok := j.meta.statuses[s.ID]; ok {
		return id, nil
	}
	id, err := firstID(ctx, j.Pool,
		q(`SELECT id FROM statuses WHERE hq_id=$1`, s.ID),
		q(`UPDATE statuses SET hq_id=$1 WHERE name=$2 AND hq_id IS NULL RETURNING id`, s.ID, s.Name),
		// 總部可能有多個同名狀態
		q(`INSERT INTO statuses (hq_id, name, category) VALUES ($1,
			CASE WHEN EXISTS(SELECT 1 FROM statuses WHERE name=$2::text) THEN $2::text || ' (' || $1::text || ')' ELSE $2::text END, $3) RETURNING id`,
			s.ID, s.Name, category(s.StatusCategory.Key)))
	if err == nil {
		j.meta.statuses[s.ID] = id
	}
	return id, err
}

func (j *job) priority(ctx context.Context, p hq.Named, position int) (int64, error) {
	if id, ok := j.meta.priorities[p.ID]; ok {
		return id, nil
	}
	var id int64
	err := j.Pool.QueryRow(ctx, `SELECT id FROM priorities WHERE name=$1`, p.Name).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = j.Pool.QueryRow(ctx, `INSERT INTO priorities (name, rank) VALUES ($1, $2) RETURNING id`, p.Name, position).Scan(&id)
	}
	if err == nil {
		// 回寫需要總部 ID
		_, err = j.Pool.Exec(ctx, `UPDATE priorities SET hq_id=$2 WHERE id=$1`, id, p.ID)
		j.meta.priorities[p.ID] = id
	}
	return id, err
}

func (j *job) resolution(ctx context.Context, r hq.Named) (int64, error) {
	if id, ok := j.meta.resolutions[r.ID]; ok {
		return id, nil
	}
	var id int64
	err := j.Pool.QueryRow(ctx, `INSERT INTO resolutions (name, position) VALUES ($1, (SELECT coalesce(max(position),0)+1 FROM resolutions))
		ON CONFLICT (name) DO UPDATE SET name = resolutions.name RETURNING id`, r.Name).Scan(&id)
	if err == nil {
		_, err = j.Pool.Exec(ctx, `UPDATE resolutions SET hq_id=$2 WHERE id=$1`, id, r.ID)
		j.meta.resolutions[r.ID] = id
	}
	return id, err
}

// user 依總部名稱找帳號，沒有就建立不可登入的佔位帳號。
func (j *job) user(ctx context.Context, u *hq.User) (*int64, error) {
	if u == nil || u.Name == "" {
		return nil, nil
	}
	name := strings.ToLower(u.Name)
	if id, ok := j.meta.users[name]; ok {
		return &id, nil
	}
	display := u.DisplayName
	if display == "" {
		display = u.Name
	}
	var id int64
	err := j.Pool.QueryRow(ctx, `SELECT id FROM users WHERE hq_username=$1`, name).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		// AD 帳號與總部同名時視為同一人
		err = j.Pool.QueryRow(ctx, `UPDATE users SET hq_username=$1 WHERE username=$1 AND kind='ldap' AND hq_username IS NULL RETURNING id`, name).Scan(&id)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		err = j.Pool.QueryRow(ctx, `INSERT INTO users (username, display_name, kind, hq_username)
			VALUES (CASE WHEN EXISTS(SELECT 1 FROM users WHERE username=$1) THEN $1 || '~hq' ELSE $1 END, $2, 'placeholder', $1) RETURNING id`,
			name, display).Scan(&id)
	}
	if err != nil {
		return nil, err
	}
	j.meta.users[name] = id
	return &id, nil
}

// project 建立或更新匯入範圍內的專案與其類型、元件、版本。
// 新建的專案沒有任何成員，只有系統管理員看得到。
func (j *job) project(ctx context.Context, key string) error {
	p, err := j.HQ.Project(ctx, j.Token, key)
	if err != nil {
		return fmt.Errorf("讀取專案 %s: %w", key, err)
	}
	lead, err := j.user(ctx, p.Lead)
	if err != nil {
		return err
	}
	var id int64
	var local bool
	err = j.Pool.QueryRow(ctx, `SELECT id, hq_id IS NULL AND EXISTS(SELECT 1 FROM issues WHERE project_id=projects.id AND hq_key IS NULL)
		FROM projects WHERE hq_id=$1 OR key=$2 ORDER BY (hq_id=$1) DESC LIMIT 1`, p.ID, p.Key).Scan(&id, &local)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		err = j.Pool.QueryRow(ctx, `INSERT INTO projects (key, name, description, lead_id, hq_id) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
			p.Key, p.Name, p.Description, lead, p.ID).Scan(&id)
	case err == nil && local:
		// 同代碼的本地專案已有資料，混在一起會無法分辨
		return fmt.Errorf("本地已有自行建立的專案 %s", p.Key)
	case err == nil:
		_, err = j.Pool.Exec(ctx, `UPDATE projects SET key=$2, hq_id=$3 WHERE id=$1`, id, p.Key, p.ID)
	}
	if err != nil {
		return err
	}
	if _, err := mergeHQ(ctx, j.Pool, "projects", id, map[string]any{"name": p.Name, "description": p.Description, "lead_id": lead}); err != nil {
		return err
	}
	j.meta.projects[p.Key] = id
	for _, t := range p.IssueTypes {
		if _, err := j.issueType(ctx, id, t); err != nil {
			return err
		}
	}
	for _, c := range p.Components {
		if _, err := j.component(ctx, id, c); err != nil {
			return err
		}
		j.count("component").OK++
	}
	for n, v := range p.Versions {
		if _, err := j.version(ctx, id, v, n+1); err != nil {
			return err
		}
		j.count("version").OK++
	}
	j.count("project").OK++
	return nil
}

func (j *job) issueType(ctx context.Context, project int64, t hq.IssueType) (int64, error) {
	kind := "standard"
	switch {
	case t.Subtask:
		kind = "subtask"
	case strings.EqualFold(t.Name, "Epic") || t.Name == "史詩":
		kind = "epic"
	}
	return firstID(ctx, j.Pool,
		q(`UPDATE issue_types SET kind=$3 WHERE hq_id=$1 AND project_id=$2 RETURNING id`, t.ID, project, kind),
		q(`UPDATE issue_types SET hq_id=$1, kind=$3 WHERE project_id=$2 AND name=$4 RETURNING id`, t.ID, project, kind, t.Name),
		q(`INSERT INTO issue_types (hq_id, project_id, name, kind) VALUES ($1,$2,$3,$4) RETURNING id`, t.ID, project, t.Name, kind))
}

func (j *job) component(ctx context.Context, project int64, c hq.Named) (int64, error) {
	id, err := firstID(ctx, j.Pool,
		q(`SELECT id FROM components WHERE hq_id=$1 AND project_id=$2`, c.ID, project),
		q(`UPDATE components SET hq_id=$1 WHERE project_id=$2 AND name=$3 RETURNING id`, c.ID, project, c.Name),
		q(`INSERT INTO components (hq_id, project_id, name) VALUES ($1,$2,$3) RETURNING id`, c.ID, project, c.Name))
	if err != nil || j.lookupOnly {
		return id, err
	}
	_, err = mergeHQ(ctx, j.Pool, "components", id, map[string]any{"name": c.Name, "description": c.Description})
	return id, err
}

func date(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (j *job) version(ctx context.Context, project int64, v hq.Version, position int) (int64, error) {
	id, err := firstID(ctx, j.Pool,
		q(`SELECT id FROM versions WHERE hq_id=$1 AND project_id=$2`, v.ID, project),
		q(`UPDATE versions SET hq_id=$1 WHERE project_id=$2 AND name=$3 RETURNING id`, v.ID, project, v.Name),
		q(`INSERT INTO versions (hq_id, project_id, name) VALUES ($1,$2,$3) RETURNING id`, v.ID, project, v.Name))
	if err != nil || j.lookupOnly {
		return id, err
	}
	if position > 0 {
		if _, err := j.Pool.Exec(ctx, `UPDATE versions SET position=$2 WHERE id=$1`, id, position); err != nil {
			return 0, err
		}
	}
	_, err = mergeHQ(ctx, j.Pool, "versions", id, map[string]any{"name": v.Name, "description": v.Description,
		"released": v.Released, "archived": v.Archived, "start_date": date(v.StartDate), "release_date": date(v.ReleaseDate)})
	return id, err
}

// loadMetadata 匯入中繼資料與欄位對應。
func (j *job) loadMetadata(ctx context.Context) (*metadata, error) {
	m := &metadata{projects: map[string]int64{}, custom: map[string]customField{}, priorities: map[string]int64{},
		resolutions: map[string]int64{}, statuses: map[string]int64{}, users: map[string]int64{}}
	j.meta = m
	statuses, err := j.HQ.Statuses(ctx, j.Token)
	if err != nil {
		return nil, err
	}
	for _, s := range statuses {
		if _, err := j.status(ctx, s); err != nil {
			return nil, err
		}
	}
	priorities, err := j.HQ.Priorities(ctx, j.Token)
	if err != nil {
		return nil, err
	}
	for n, p := range priorities {
		if _, err := j.priority(ctx, p, n+1); err != nil {
			return nil, err
		}
	}
	resolutions, err := j.HQ.Resolutions(ctx, j.Token)
	if err != nil {
		return nil, err
	}
	for _, r := range resolutions {
		if _, err := j.resolution(ctx, r); err != nil {
			return nil, err
		}
	}
	links, err := j.HQ.LinkTypes(ctx, j.Token)
	if err != nil {
		return nil, err
	}
	for _, l := range links {
		if _, err := j.linkType(ctx, l); err != nil {
			return nil, err
		}
	}
	fields, err := j.HQ.Fields(ctx, j.Token)
	if err != nil {
		return nil, err
	}
	for _, f := range fields {
		if !f.Custom {
			continue
		}
		switch f.Schema.Custom {
		case epicLinkField:
			m.epicLink = f.ID
			continue
		case parentLinkField:
			m.parentLink = f.ID
			continue
		}
		if agileFields[f.Schema.Custom] {
			continue
		}
		_, short, _ := strings.Cut(f.Schema.Custom, ":")
		kind := fieldTypes[short]
		if kind == "" {
			kind = "unsupported"
		}
		id, err := firstID(ctx, j.Pool,
			q(`SELECT id FROM custom_fields WHERE hq_id=$1`, f.ID),
			q(`UPDATE custom_fields SET hq_id=$1 WHERE name=$2 AND type=$3 AND hq_id IS NULL RETURNING id`, f.ID, f.Name, kind),
			q(`INSERT INTO custom_fields (hq_id, name, type) VALUES ($1,
				CASE WHEN EXISTS(SELECT 1 FROM custom_fields WHERE name=$2::text) THEN $2::text || ' (' || $1::text || ')' ELSE $2::text END, $3) RETURNING id`,
				f.ID, f.Name, kind))
		if err != nil {
			return nil, err
		}
		// 以本地類型為準（先前已匯入的欄位不因總部設定改變型別）
		if err := j.Pool.QueryRow(ctx, `SELECT type FROM custom_fields WHERE id=$1`, id).Scan(&kind); err != nil {
			return nil, err
		}
		m.custom[f.ID] = customField{id, kind}
		j.count("field").OK++
	}
	for _, key := range j.run.Projects {
		if err := j.project(ctx, key); err != nil {
			if errors.Is(err, hq.ErrUnauthorized) || ctx.Err() != nil {
				return nil, err
			}
			j.note(ctx, "project", key, "failed", err.Error())
		}
	}
	return m, nil
}

func (j *job) linkType(ctx context.Context, l hq.LinkType) (int64, error) {
	return firstID(ctx, j.Pool,
		q(`SELECT id FROM link_types WHERE hq_id=$1`, l.ID),
		q(`UPDATE link_types SET hq_id=$1, outward=$3, inward=$4 WHERE name=$2 AND hq_id IS NULL RETURNING id`, l.ID, l.Name, l.Outward, l.Inward),
		q(`INSERT INTO link_types (hq_id, name, outward, inward) VALUES ($1,$2,$3,$4) RETURNING id`, l.ID, l.Name, l.Outward, l.Inward))
}
