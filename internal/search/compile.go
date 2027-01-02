package search

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/linuxxunil/oh-my-jira/internal/issue"
	"github.com/linuxxunil/oh-my-jira/internal/jql"
	"github.com/linuxxunil/oh-my-jira/internal/perm"
)

type m = map[string]any

func term(field string, v any) m    { return m{"term": m{field: v}} }
func terms(field string, v any) m   { return m{"terms": m{field: v}} }
func exists(field string) m         { return m{"exists": m{"field": field}} }
func not(q ...m) m                  { return m{"bool": m{"must_not": q}} }
func all(q ...m) m                  { return m{"bool": m{"filter": q}} }
func anyOf(q ...m) m                { return m{"bool": m{"should": q, "minimum_should_match": 1}} }
func rangeOf(f, op string, v any) m { return m{"range": m{f: m{op: v}}} }

var rangeOps = map[jql.Op]string{jql.Gt: "gt", jql.Ge: "gte", jql.Lt: "lt", jql.Le: "lte"}

type compiler struct {
	s   *Service
	ctx context.Context
	a   issue.Actor
	now time.Time
}

func unsupported(detail string) error { return &jql.Error{Code: "jql_unsupported", Detail: detail} }
func unknownValue(v string) error     { return &jql.Error{Code: "jql_unknown_value", Detail: v} }

func (c *compiler) compile(e jql.Expr) (m, error) {
	switch x := e.(type) {
	case nil:
		return m{"match_all": m{}}, nil
	case jql.And:
		var out []m
		for _, sub := range x {
			q, err := c.compile(sub)
			if err != nil {
				return nil, err
			}
			out = append(out, q)
		}
		return all(out...), nil
	case jql.Or:
		var out []m
		for _, sub := range x {
			q, err := c.compile(sub)
			if err != nil {
				return nil, err
			}
			out = append(out, q)
		}
		return anyOf(out...), nil
	case jql.Not:
		q, err := c.compile(x.X)
		if err != nil {
			return nil, err
		}
		return not(q), nil
	case jql.Clause:
		return c.clause(x)
	}
	return nil, unsupported("expression")
}

// ids 以 SQL 把名稱解析成 ID；找不到任何符合者視為未知的值。
func (c *compiler) ids(value, query string, args ...any) ([]int64, error) {
	rows, err := c.s.Pool.Query(c.ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	if rows.Err() == nil && len(out) == 0 {
		return nil, unknownValue(value)
	}
	return out, rows.Err()
}

// membership 處理 =、!=、in、not in、is empty；!= 與 not in 依 Jira 慣例排除空值。
func membership(cl jql.Clause, field string, resolve func(jql.Value) ([]any, error)) (m, error) {
	switch cl.Op {
	case jql.IsEmpty:
		return not(exists(field)), nil
	case jql.NotEmpty:
		return exists(field), nil
	case jql.Eq, jql.Ne, jql.In, jql.NotIn:
		values := []any{}
		for _, v := range cl.Values {
			list, err := resolve(v)
			if err != nil {
				return nil, err
			}
			values = append(values, list...)
		}
		q := terms(field, values)
		if cl.Op == jql.Ne || cl.Op == jql.NotIn {
			return all(exists(field), not(q)), nil
		}
		return q, nil
	}
	return nil, unsupported(cl.Field + " " + string(cl.Op))
}

func anys[T any](in []T) []any {
	out := make([]any, len(in))
	for i, v := range in {
		out[i] = v
	}
	return out
}

// named 解析「名稱 → ID」的欄位。
func (c *compiler) named(cl jql.Clause, field, query string, extra ...any) (m, error) {
	return membership(cl, field, func(v jql.Value) ([]any, error) {
		if v.Func != "" {
			return nil, unsupported(v.Func + "()")
		}
		ids, err := c.ids(v.Text, query, append([]any{v.Text}, extra...)...)
		return anys(ids), err
	})
}

func (c *compiler) users(v jql.Value) ([]int64, error) {
	switch strings.ToLower(v.Func) {
	case "":
		return c.ids(v.Text, `SELECT id FROM users WHERE username = $1::citext OR hq_username = $1::citext OR lower(display_name) = lower($1)`, v.Text)
	case "currentuser":
		return []int64{c.a.User.ID}, nil
	case "membersof":
		if len(v.Args) != 1 {
			return nil, unsupported("membersOf() 需要群組名稱")
		}
		return c.ids(v.Args[0], `SELECT m.user_id FROM group_members m JOIN groups g ON g.id=m.group_id WHERE g.name = $1::citext`, v.Args[0])
	}
	return nil, unsupported(v.Func + "()")
}

func (c *compiler) browsable() ([]int64, bool) { return c.a.Perms.Projects(perm.Browse) }

var categories = map[string]string{"to do": "todo", "todo": "todo", "new": "todo", "待辦": "todo",
	"in progress": "doing", "doing": "doing", "indeterminate": "doing", "進行中": "doing", "done": "done", "complete": "done", "完成": "done"}

func (c *compiler) clause(cl jql.Clause) (m, error) {
	name := strings.ToLower(cl.Field)
	projects, admin := c.browsable()
	switch name {
	case "project":
		return c.named(cl, "projectId", `SELECT id FROM projects WHERE (upper(key)=upper($1) OR lower(name)=lower($1)) AND ($2 OR id = ANY($3))`, admin, projects)
	case "key", "issuekey", "id", "issue":
		if op, ok := rangeOps[cl.Op]; ok {
			prefix, num := splitKey(strings.ToUpper(cl.Values[0].Text))
			return all(term("keyPrefix", prefix), rangeOf("keyNum", op, num)), nil
		}
		return membership(cl, "keys", func(v jql.Value) ([]any, error) { return []any{strings.ToUpper(v.Text)}, nil })
	case "type", "issuetype":
		return c.named(cl, "typeId", `SELECT id FROM issue_types WHERE name = $1::citext AND ($2 OR project_id = ANY($3))`, admin, projects)
	case "status":
		return c.named(cl, "statusId", `SELECT id FROM statuses WHERE name = $1::citext`)
	case "statuscategory":
		return membership(cl, "statusId", func(v jql.Value) ([]any, error) {
			ids, err := c.ids(v.Text, `SELECT id FROM statuses WHERE category = $1`, categories[strings.ToLower(v.Text)])
			return anys(ids), err
		})
	case "resolution":
		if len(cl.Values) == 1 && strings.EqualFold(cl.Values[0].Text, "unresolved") {
			switch cl.Op {
			case jql.Eq, jql.In:
				return not(exists("resolutionId")), nil
			case jql.Ne, jql.NotIn:
				return exists("resolutionId"), nil
			}
		}
		return c.named(cl, "resolutionId", `SELECT id FROM resolutions WHERE name = $1::citext`)
	case "priority":
		if op, ok := rangeOps[cl.Op]; ok {
			// priorities.rank 越小越高，比較方向相反
			ids, err := c.ids(cl.Values[0].Text, `SELECT rank::bigint FROM priorities WHERE name = $1::citext`, cl.Values[0].Text)
			if err != nil {
				return nil, err
			}
			flip := map[string]string{"gt": "lt", "gte": "lte", "lt": "gt", "lte": "gte"}
			return rangeOf("priorityRank", flip[op], ids[0]), nil
		}
		return c.named(cl, "priorityId", `SELECT id FROM priorities WHERE name = $1::citext`)
	case "assignee", "reporter", "creator":
		return membership(cl, name+"Id", func(v jql.Value) ([]any, error) {
			ids, err := c.users(v)
			return anys(ids), err
		})
	case "labels", "label":
		return membership(cl, "labels", func(v jql.Value) ([]any, error) { return []any{strings.ToLower(v.Text)}, nil })
	case "component", "components":
		return c.named(cl, "componentIds", `SELECT id FROM components WHERE name = $1::citext AND ($2 OR project_id = ANY($3))`, admin, projects)
	case "fixversion", "affectedversion":
		field := "fixVersionIds"
		if name == "affectedversion" {
			field = "affectedVersionIds"
		}
		return membership(cl, field, func(v jql.Value) ([]any, error) {
			var ids []int64
			var err error
			switch strings.ToLower(v.Func) {
			case "":
				ids, err = c.ids(v.Text, `SELECT id FROM versions WHERE name = $1::citext AND ($2 OR project_id = ANY($3))`, v.Text, admin, projects)
			case "releasedversions", "unreleasedversions":
				ids, err = c.ids(v.Func, `SELECT id FROM versions WHERE released = $1 AND NOT archived AND ($2 OR project_id = ANY($3))`,
					strings.EqualFold(v.Func, "releasedVersions"), admin, projects)
				if unknown, ok := err.(*jql.Error); ok && unknown.Code == "jql_unknown_value" {
					return []any{}, nil
				}
			default:
				return nil, unsupported(v.Func + "()")
			}
			return anys(ids), err
		})
	case "sprint":
		return membership(cl, "sprintId", func(v jql.Value) ([]any, error) {
			states := map[string]string{"opensprints": "active", "closedsprints": "closed", "futuresprints": "future"}
			switch {
			case v.Func != "":
				state, ok := states[strings.ToLower(v.Func)]
				if !ok {
					return nil, unsupported(v.Func + "()")
				}
				ids, err := c.ids(v.Func, `SELECT id FROM sprints WHERE state = $1`, state)
				if unknown, ok := err.(*jql.Error); ok && unknown.Code == "jql_unknown_value" {
					return []any{}, nil
				}
				return anys(ids), err
			default:
				n, err := strconv.ParseInt(v.Text, 10, 64)
				if err != nil {
					n = 0
				}
				ids, err := c.ids(v.Text, `SELECT id FROM sprints WHERE id = $1 OR lower(name) = lower($2)`, n, v.Text)
				return anys(ids), err
			}
		})
	case "created", "createddate":
		return c.date(cl, "created", false)
	case "updated", "updateddate":
		return c.date(cl, "updated", false)
	case "resolved", "resolutiondate":
		return c.date(cl, "resolved", false)
	case "due", "duedate":
		return c.date(cl, "due", true)
	case "summary", "description", "environment":
		return c.text(cl, []string{name})
	case "comment":
		return c.text(cl, []string{"comments"})
	case "text":
		return c.text(cl, []string{"summary", "description", "environment", "comments", "custom.*_t"})
	case "parent", "epic link", "parent link":
		field := map[string]string{"parent": "parentId", "epic link": "epicId", "parent link": "parentLinkId"}[name]
		return membership(cl, field, func(v jql.Value) ([]any, error) {
			ids, err := c.ids(v.Text, `SELECT i.id FROM issues i LEFT JOIN issue_aliases a ON a.issue_id=i.id
				WHERE (i.key = upper($1) OR a.alias = upper($1)) AND ($2 OR i.project_id = ANY($3)) LIMIT 1`, v.Text, admin, projects)
			return anys(ids), err
		})
	}
	return c.custom(cl)
}

var cfRef = regexp.MustCompile(`(?i)^cf\[(\d+)\]$`)

func (c *compiler) custom(cl jql.Clause) (m, error) {
	var id int64
	var fieldType string
	var err error
	if ref := cfRef.FindStringSubmatch(cl.Field); ref != nil {
		n, _ := strconv.ParseInt(ref[1], 10, 64)
		err = c.s.Pool.QueryRow(c.ctx, `SELECT id, type FROM custom_fields WHERE id=$1`, n).Scan(&id, &fieldType)
	} else {
		err = c.s.Pool.QueryRow(c.ctx, `SELECT id, type FROM custom_fields WHERE lower(name)=lower($1)`, cl.Field).Scan(&id, &fieldType)
	}
	if err != nil {
		return nil, &jql.Error{Code: "jql_unknown_field", Detail: cl.Field}
	}
	base := "custom.cf_" + strconv.FormatInt(id, 10)
	switch fieldType {
	case "text", "textarea":
		return c.text(cl, []string{base + "_t"})
	case "number":
		if op, ok := rangeOps[cl.Op]; ok {
			n, err := strconv.ParseFloat(cl.Values[0].Text, 64)
			if err != nil {
				return nil, unknownValue(cl.Values[0].Text)
			}
			return rangeOf(base+"_n", op, n), nil
		}
		return membership(cl, base+"_n", func(v jql.Value) ([]any, error) {
			n, err := strconv.ParseFloat(v.Text, 64)
			if err != nil {
				return nil, unknownValue(v.Text)
			}
			return []any{n}, nil
		})
	case "date":
		return c.date(cl, base+"_d", true)
	case "user":
		return membership(cl, base+"_k", func(v jql.Value) ([]any, error) {
			ids, err := c.users(v)
			out := []any{}
			for _, id := range ids {
				out = append(out, strconv.FormatInt(id, 10))
			}
			return out, err
		})
	case "version":
		return membership(cl, base+"_k", func(v jql.Value) ([]any, error) {
			ids, err := c.ids(v.Text, `SELECT id FROM versions WHERE name = $1::citext`, v.Text)
			out := []any{}
			for _, id := range ids {
				out = append(out, strconv.FormatInt(id, 10))
			}
			return out, err
		})
	case "select", "multiselect", "labels", "cascade":
		return membership(cl, base+"_k", func(v jql.Value) ([]any, error) { return []any{v.Text}, nil })
	}
	return nil, unsupported(cl.Field)
}

// text 做子字串比對：以固定長度 n-gram 的片語查詢，中文不需斷詞。
func (c *compiler) text(cl jql.Clause, fields []string) (m, error) {
	if cl.Op != jql.Contains && cl.Op != jql.Excludes {
		return nil, unsupported(cl.Field + " " + string(cl.Op))
	}
	input := strings.TrimSpace(cl.Values[0].Text)
	var words []string
	// \"完整片語\" 視為一個詞；否則以空白分詞，全部都要符合
	if phrase, ok := strings.CutPrefix(input, `\"`); ok {
		words = []string{strings.TrimSuffix(phrase, `\"`)}
	} else {
		words = strings.Fields(input)
	}
	if len(words) == 0 || utf8.RuneCountInString(input) > 200 || len(words) > 20 {
		return nil, unknownValue(input)
	}
	var out []m
	for _, w := range words {
		gram := ".g" + strconv.Itoa(min(utf8.RuneCountInString(w), 3))
		list := make([]string, len(fields))
		for i, f := range fields {
			list[i] = f + gram
		}
		out = append(out, m{"multi_match": m{"query": w, "type": "phrase", "fields": list}})
	}
	q := all(out...)
	if cl.Op == jql.Excludes {
		return not(q), nil
	}
	return q, nil
}

var (
	relative = regexp.MustCompile(`^([+-])?((?:\d+[wdhm]\s*)+)$`)
	part     = regexp.MustCompile(`(\d+)([wdhm])`)
	units    = map[string]time.Duration{"w": 7 * 24 * time.Hour, "d": 24 * time.Hour, "h": time.Hour, "m": time.Minute}
)

func offset(text string) (time.Duration, bool) {
	match := relative.FindStringSubmatch(strings.TrimSpace(text))
	if match == nil {
		return 0, false
	}
	var total time.Duration
	for _, p := range part.FindAllStringSubmatch(match[2], -1) {
		n, _ := strconv.Atoi(p[1])
		total += time.Duration(n) * units[p[2]]
	}
	if match[1] == "-" {
		total = -total
	}
	return total, true
}

// moment 解析日期值：相對時間、yyyy-MM-dd [HH:mm] 或日期函式。
func (c *compiler) moment(v jql.Value) (time.Time, error) {
	if v.Func != "" {
		return c.function(v)
	}
	if d, ok := offset(v.Text); ok {
		return c.now.Add(d), nil
	}
	for _, layout := range []string{"2006-01-02", "2006/01/02", "2006-01-02 15:04", "2006/01/02 15:04"} {
		if t, err := time.ParseInLocation(layout, v.Text, c.now.Location()); err == nil {
			return t, nil
		}
	}
	return time.Time{}, unknownValue(v.Text)
}

// function 支援 now() 與 startOf/endOf Day、Week（週一起）、Month、Year，可帶位移。
func (c *compiler) function(v jql.Value) (time.Time, error) {
	name := strings.ToLower(v.Func)
	if name == "now" {
		return c.now, nil
	}
	start, isStart := strings.CutPrefix(name, "startof")
	unit := start
	if !isStart {
		var ok bool
		if unit, ok = strings.CutPrefix(name, "endof"); !ok {
			return time.Time{}, unsupported(v.Func + "()")
		}
	}
	shift, extra := 0, time.Duration(0)
	if len(v.Args) > 0 {
		if n, err := strconv.Atoi(v.Args[0]); err == nil {
			shift = n
		} else if d, ok := offset(v.Args[0]); ok {
			extra = d
		} else {
			return time.Time{}, unknownValue(v.Args[0])
		}
	}
	y, mo, d := c.now.Date()
	day := time.Date(y, mo, d, 0, 0, 0, 0, c.now.Location())
	var from, to time.Time
	switch unit {
	case "day":
		from = day.AddDate(0, 0, shift)
		to = from.AddDate(0, 0, 1)
	case "week":
		from = day.AddDate(0, 0, -(int(day.Weekday())+6)%7+7*shift)
		to = from.AddDate(0, 0, 7)
	case "month":
		from = time.Date(y, mo+time.Month(shift), 1, 0, 0, 0, 0, c.now.Location())
		to = from.AddDate(0, 1, 0)
	case "year":
		from = time.Date(y+shift, 1, 1, 0, 0, 0, 0, c.now.Location())
		to = from.AddDate(1, 0, 0)
	default:
		return time.Time{}, unsupported(v.Func + "()")
	}
	if isStart {
		return from.Add(extra), nil
	}
	return to.Add(-time.Millisecond).Add(extra), nil
}

func (c *compiler) date(cl jql.Clause, field string, dateOnly bool) (m, error) {
	switch cl.Op {
	case jql.IsEmpty:
		return not(exists(field)), nil
	case jql.NotEmpty:
		return exists(field), nil
	}
	if len(cl.Values) == 0 {
		return nil, unsupported(cl.Field + " " + string(cl.Op))
	}
	format := func(t time.Time) string {
		if dateOnly {
			return t.Format(time.DateOnly)
		}
		return t.Format(time.RFC3339Nano)
	}
	var values []string
	for _, v := range cl.Values {
		t, err := c.moment(v)
		if err != nil {
			return nil, err
		}
		values = append(values, format(t))
	}
	if op, ok := rangeOps[cl.Op]; ok {
		return rangeOf(field, op, values[0]), nil
	}
	q := terms(field, values)
	switch cl.Op {
	case jql.Eq, jql.In:
		return q, nil
	case jql.Ne, jql.NotIn:
		return all(exists(field), not(q)), nil
	}
	return nil, unsupported(cl.Field + " " + string(cl.Op))
}

var sortFields = map[string][]string{
	"key": {"keyPrefix", "keyNum"}, "issuekey": {"keyPrefix", "keyNum"}, "project": {"keyPrefix"}, "priority": {"priorityRank"},
	"status": {"statusId"}, "type": {"typeId"}, "issuetype": {"typeId"}, "assignee": {"assigneeName"}, "reporter": {"reporterName"},
	"created": {"created"}, "updated": {"updated"}, "resolved": {"resolved"}, "resolutiondate": {"resolved"},
	"due": {"due"}, "duedate": {"due"}, "summary": {"summary.sort"}, "rank": {"rank"},
}

func sorting(order []jql.Order) ([]m, error) {
	if len(order) == 0 {
		order = []jql.Order{{Field: "created", Desc: true}}
	}
	out := []m{}
	var used []string
	for _, o := range order {
		fields, ok := sortFields[strings.ToLower(o.Field)]
		if !ok {
			return nil, unsupported("ORDER BY " + o.Field)
		}
		desc := o.Desc
		if strings.EqualFold(o.Field, "priority") {
			desc = !desc // DESC 代表最高優先在前（rank 最小）
		}
		direction := "asc"
		if desc {
			direction = "desc"
		}
		for _, f := range fields {
			if !slices.Contains(used, f) {
				used = append(used, f)
				out = append(out, m{f: m{"order": direction, "missing": "_last"}})
			}
		}
	}
	return append(out, m{"id": m{"order": "desc"}}), nil
}
