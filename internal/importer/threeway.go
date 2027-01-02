package importer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/linuxxunil/oh-my-jira/internal/hq"
)

// 三方合併：以上次匯入的總部內容為基準，逐欄比較本地與總部目前內容。
// 只有總部改 → 套用到本地；兩邊改成相同 → 只推進基準；兩邊改成不同 → 衝突，雙方都不動。
//
// 欄位的本地表示法直接由匯入的寫入邏輯產生（寫入、取快照、回滾），所有欄位走同一套規則。

// row 是一張 issue 可合併欄位的快照。status 含解決方式，兩者一起處理。
type row map[string]json.RawMessage

const snapshotSQL = `SELECT jsonb_build_object(
		'summary', summary, 'description', description, 'environment', environment, 'type_id', type_id,
		'status', jsonb_build_object('status_id', status_id, 'resolution_id', resolution_id),
		'priority_id', priority_id, 'assignee_id', assignee_id, 'reporter_id', reporter_id,
		'labels', (SELECT coalesce(jsonb_agg(l ORDER BY l), '[]') FROM unnest(labels) l WHERE l NOT LIKE 'ohj-%'),
		'duedate', duedate, 'original_estimate', original_estimate, 'remaining_estimate', remaining_estimate,
		'components', (SELECT coalesce(jsonb_agg(component_id ORDER BY component_id), '[]') FROM issue_components WHERE issue_id=issues.id),
		'fix', (SELECT coalesce(jsonb_agg(version_id ORDER BY version_id), '[]') FROM issue_versions WHERE issue_id=issues.id AND kind='fix'),
		'affects', (SELECT coalesce(jsonb_agg(version_id ORDER BY version_id), '[]') FROM issue_versions WHERE issue_id=issues.id AND kind='affects'))
	|| (SELECT coalesce(jsonb_object_agg('custom.' || key, value), '{}') FROM jsonb_each(custom)),
	time_spent, resolved_at::text
	FROM issues WHERE id=$1`

type snapshot struct {
	fields   row
	spent    int
	resolved *string
}

func takeSnapshot(ctx context.Context, tx pgx.Tx, id int64) (snapshot, error) {
	var s snapshot
	err := tx.QueryRow(ctx, snapshotSQL, id).Scan(&s.fields, &s.spent, &s.resolved)
	return s, err
}

var parentColumns = [3]string{"parent_id", "epic_id", "parent_link_id"}

// written 回傳「若把 src 寫入本地會得到的欄位值」，不留下任何修改。
func (j *job) written(ctx context.Context, tx pgx.Tx, id, project int64, src source) (snapshot, error) {
	sp, err := tx.Begin(ctx)
	if err != nil {
		return snapshot{}, err
	}
	defer func() { _ = sp.Rollback(ctx) }()
	if _, err := j.writeIssue(ctx, sp, id, project, src); err != nil {
		return snapshot{}, err
	}
	return takeSnapshot(ctx, sp, id)
}

func same(field string, a, b json.RawMessage) bool {
	switch field {
	case "summary", "description", "environment":
		var x, y string
		if json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil {
			return text(x) == text(y)
		}
	}
	null := json.RawMessage("null")
	if a == nil {
		a = null
	}
	if b == nil {
		b = null
	}
	return bytes.Equal(a, b)
}

// rawNames 是本地欄位對應的總部欄位名稱；衝突的欄位基準不推進。
func (j *job) rawNames(field string) []string {
	switch field {
	case "status":
		return []string{"status", "resolution"}
	case "type_id":
		return []string{"issuetype"}
	case "priority_id":
		return []string{"priority"}
	case "assignee_id":
		return []string{"assignee"}
	case "reporter_id":
		return []string{"reporter"}
	case "original_estimate":
		return []string{"timeoriginalestimate"}
	case "remaining_estimate":
		return []string{"timeestimate"}
	case "fix":
		return []string{"fixVersions"}
	case "affects":
		return []string{"versions"}
	case "parent_id":
		return []string{"parent"}
	case "epic_id":
		return []string{j.meta.epicLink}
	case "parent_link_id":
		return []string{j.meta.parentLink}
	}
	if custom, ok := strings.CutPrefix(field, "custom."); ok {
		for hqID, f := range j.meta.custom {
			if custom == itoa(f.id) {
				return []string{hqID}
			}
		}
		return nil
	}
	return []string{field}
}

// threeWay 在交易內合併一張本地改過的 issue，回傳要存成新基準的總部欄位。
// parents 是基準與總部目前的父子關係對象。
func (j *job) threeWay(ctx context.Context, tx pgx.Tx, id, project int64, src source, baseData []byte, parents [2][3]*int64) (map[string]json.RawMessage, error) {
	var baseRaw map[string]json.RawMessage
	var baseFields fields
	if err := errors.Join(json.Unmarshal(baseData, &baseRaw), json.Unmarshal(baseData, &baseFields)); err != nil {
		return nil, err
	}
	current, err := takeSnapshot(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	var currentParents [3]*int64
	if err := tx.QueryRow(ctx, `SELECT parent_id, epic_id, parent_link_id FROM issues WHERE id=$1`, id).
		Scan(&currentParents[0], &currentParents[1], &currentParents[2]); err != nil {
		return nil, err
	}
	// 舊的基準內容不可用來更新版本、元件等中繼資料
	j.lookupOnly = true
	base, err := j.written(ctx, tx, id, project, source{raw: hq.Issue{ID: src.raw.ID, Key: src.raw.Key, Fields: baseRaw}, f: baseFields})
	j.lookupOnly = false
	if err != nil {
		return nil, err
	}
	remote, err := j.written(ctx, tx, id, project, src)
	if err != nil {
		return nil, err
	}
	for n, column := range parentColumns {
		for _, v := range []struct {
			into row
			id   *int64
		}{{current.fields, currentParents[n]}, {base.fields, parents[0][n]}, {remote.fields, parents[1][n]}} {
			raw, err := json.Marshal(v.id)
			if err != nil {
				return nil, err
			}
			v.into[column] = raw
		}
	}
	names := map[string]bool{}
	for _, r := range []row{current.fields, base.fields, remote.fields} {
		for k := range r {
			names[k] = true
		}
	}
	next := maps.Clone(src.raw.Fields)
	apply := row{}
	conflicts := []string{}
	for _, field := range slices.Sorted(maps.Keys(names)) {
		c, b, h := current.fields[field], base.fields[field], remote.fields[field]
		switch {
		case same(field, h, b), same(field, c, h):
		case same(field, c, b):
			apply[field] = h
		default:
			conflicts = append(conflicts, field)
			keep := map[string]json.RawMessage{}
			for _, name := range j.rawNames(field) {
				if name == "" {
					continue
				}
				keep[name] = next[name]
				if old, ok := baseRaw[name]; ok {
					next[name] = old
				} else {
					next[name] = json.RawMessage("null")
				}
			}
			value := h
			if value == nil {
				value = json.RawMessage("null")
			}
			raw, err := json.Marshal(keep)
			if err != nil {
				return nil, err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO hq_conflicts (issue_id, field, value, raw) VALUES ($1,$2,$3,$4)
				ON CONFLICT (issue_id, field) DO UPDATE SET value=$3, raw=$4`, id, field, string(value), string(raw)); err != nil {
				return nil, err
			}
			j.note(ctx, "update", src.raw.Key, "conflict", field)
		}
	}
	// 不再衝突的項目移除
	if _, err := tx.Exec(ctx, `DELETE FROM hq_conflicts WHERE issue_id=$1 AND NOT (field=ANY($2))`, id, conflicts); err != nil {
		return nil, err
	}
	if err := applyFields(ctx, tx, id, apply); err != nil {
		return nil, err
	}
	if _, ok := apply["status"]; ok {
		if _, err := tx.Exec(ctx, `UPDATE issues SET resolved_at=$2::timestamptz WHERE id=$1`, id, remote.resolved); err != nil {
			return nil, err
		}
	}
	// 工時只加上總部的增減量，保留本地登記的部分
	if delta := remote.spent - base.spent; delta != 0 {
		if _, err := tx.Exec(ctx, `UPDATE issues SET time_spent=greatest(time_spent+$2, 0) WHERE id=$1`, id, delta); err != nil {
			return nil, err
		}
	}
	if len(apply) > 0 {
		updated, err := parseTime(src.f.Updated)
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `UPDATE issues SET updated_at=greatest(updated_at, $2) WHERE id=$1`, id, updated); err != nil {
			return nil, err
		}
	}
	return next, nil
}

// applyFields 把快照格式的值寫入 issue。欄位名稱只來自快照的固定鍵。
func applyFields(ctx context.Context, tx pgx.Tx, id int64, apply row) error {
	columns := row{}
	for field, value := range apply {
		switch {
		case field == "status":
			var s map[string]json.RawMessage
			if err := json.Unmarshal(value, &s); err != nil {
				return err
			}
			maps.Copy(columns, s)
		case strings.HasPrefix(field, "custom."):
			key := strings.TrimPrefix(field, "custom.")
			var err error
			if value == nil || string(value) == "null" {
				_, err = tx.Exec(ctx, `UPDATE issues SET custom = custom - $2::text WHERE id=$1`, id, key)
			} else {
				_, err = tx.Exec(ctx, `UPDATE issues SET custom = custom || jsonb_build_object($2::text, $3::jsonb) WHERE id=$1`, id, key, string(value))
			}
			if err != nil {
				return err
			}
		case field == "components" || field == "fix" || field == "affects":
			var ids []int64
			if err := json.Unmarshal(value, &ids); err != nil {
				return err
			}
			var err error
			if field == "components" {
				if _, err = tx.Exec(ctx, `DELETE FROM issue_components WHERE issue_id=$1`, id); err == nil {
					_, err = tx.Exec(ctx, `INSERT INTO issue_components SELECT $1::bigint, unnest($2::bigint[])`, id, ids)
				}
			} else if _, err = tx.Exec(ctx, `DELETE FROM issue_versions WHERE issue_id=$1 AND kind=$2`, id, field); err == nil {
				_, err = tx.Exec(ctx, `INSERT INTO issue_versions SELECT $1::bigint, unnest($2::bigint[]), $3::text`, id, ids, field)
			}
			if err != nil {
				return err
			}
		default:
			columns[field] = value
		}
	}
	if len(columns) == 0 {
		return nil
	}
	raw, err := json.Marshal(columns)
	if err != nil {
		return err
	}
	list := strings.Join(slices.Sorted(maps.Keys(columns)), ", ")
	_, err = tx.Exec(ctx, `UPDATE issues SET (`+list+`, id) = (SELECT `+list+`, id FROM jsonb_populate_record(issues, $2::jsonb)) WHERE id=$1`, id, string(raw))
	return err
}

// Resolve 解決一筆衝突：choice 為 "hq" 採用總部值，"local" 保留本地值。不向總部發任何請求。
// 基準推進到當時的總部內容，保留本地者之後由回寫重新讀取總部確認後寫出。
func (s *Service) Resolve(ctx context.Context, actor int64, key, field, choice string) error {
	if choice != "hq" && choice != "local" {
		return errors.New("invalid_choice")
	}
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var id int64
		var value, raw []byte
		if err := tx.QueryRow(ctx, `SELECT i.id, c.value, c.raw FROM hq_conflicts c JOIN issues i ON i.id=c.issue_id
			WHERE i.key=$1 AND c.field=$2 FOR UPDATE OF c, i`, key, field).Scan(&id, &value, &raw); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE hq_base SET data = data || $2::jsonb WHERE issue_id=$1`, id, string(raw)); err != nil {
			return err
		}
		if choice == "hq" {
			if err := applyFields(ctx, tx, id, row{field: value}); err != nil {
				return err
			}
			item, err := json.Marshal([]map[string]string{{"field": field, "toText": "採用總部的值"}})
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO changes (issue_id, actor_id, source, items) VALUES ($1,$2,'import',$3)`, id, actor, item); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `DELETE FROM hq_conflicts WHERE issue_id=$1 AND field=$2`, id, field)
		return err
	})
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// canonical 讓同一份 JSON 不論空白與鍵順序都得到相同字串（基準經資料庫讀回後格式會不同）。
func canonical(raw json.RawMessage) string {
	var v any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if d.Decode(&v) != nil {
		return string(raw)
	}
	out, err := json.Marshal(v)
	if err != nil {
		return string(raw)
	}
	return string(out)
}
