package structure

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/linuxxunil/oh-my-jira/internal/issue"
	"github.com/linuxxunil/oh-my-jira/internal/jql"
	"github.com/linuxxunil/oh-my-jira/internal/perm"
	"github.com/linuxxunil/oh-my-jira/internal/search"
)

const (
	maxRows    = 20000
	maxResults = 5000
	// 走訪次數上限：被過濾掉的列不佔列數，需另外限制
	maxVisits = 5 * maxRows
)

// Item 是樹中顯示的 issue 欄位。
type Item struct {
	ID                int64     `json:"id"`
	Key               string    `json:"key"`
	ProjectKey        string    `json:"projectKey"`
	Summary           string    `json:"summary"`
	TypeName          string    `json:"typeName"`
	TypeKind          string    `json:"typeKind"`
	StatusName        string    `json:"statusName"`
	StatusCategory    string    `json:"statusCategory"`
	ResolutionName    *string   `json:"resolutionName"`
	PriorityName      *string   `json:"priorityName"`
	AssigneeID        *int64    `json:"assigneeId"`
	AssigneeName      *string   `json:"assigneeName"`
	Duedate           *string   `json:"duedate"`
	OriginalEstimate  *int      `json:"originalEstimate"`
	RemainingEstimate *int      `json:"remainingEstimate"`
	TimeSpent         int       `json:"timeSpent"`
	Labels            []string  `json:"labels"`
	RefOnly           bool      `json:"refOnly"`
	Restricted        bool      `json:"restricted"`
	CanEdit           bool      `json:"canEdit"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

// Totals 是子樹彙總（含自己）；同一 issue 只計一次。
type Totals struct {
	Count             int     `json:"count"`
	Done              int     `json:"done"`
	OriginalEstimate  int     `json:"originalEstimate"`
	RemainingEstimate int     `json:"remainingEstimate"`
	TimeSpent         int     `json:"timeSpent"`
	MinDue            *string `json:"minDue"`
	MaxDue            *string `json:"maxDue"`
}

// Row 是攤平後的一列（前序走訪）。
type Row struct {
	ID       string  `json:"id"`
	NodeID   *int64  `json:"nodeId"`
	Kind     string  `json:"kind"` // issue、folder、group
	Title    string  `json:"title"`
	ParentID string  `json:"parentId"` // 空字串表示最上層
	Depth    int     `json:"depth"`
	Relation string  `json:"relation"` // 空＝手動；subtask、epic、parentLink、link:n、insert
	Issue    *Item   `json:"issue"`
	Totals   *Totals `json:"totals"`
}

type Generator struct {
	ID       int64  `json:"id"`
	ParentID *int64 `json:"parentId"`
	Kind     string `json:"kind"`
	Config   Config `json:"config"`
}

type Warning struct {
	NodeID int64  `json:"nodeId"`
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

type Forest struct {
	Rows       []*Row      `json:"rows"`
	Generators []Generator `json:"generators"`
	Warnings   []Warning   `json:"warnings"`
	Truncated  bool        `json:"truncated"`
}

type tree struct {
	row      *Row
	children []*tree
}

type edge struct {
	child    int64
	relation string
}

type builder struct {
	s      *Service
	ctx    context.Context
	a      issue.Actor
	nodes  map[int64][]Node // 依父節點（0＝最上層）
	issues map[int64]issue.Issue
	edges  map[int64][]edge
	found  map[int64][]int64        // insert 節點的結果
	keep   map[int64]map[int64]bool // filter 節點的結果
	forest *Forest
	count  int
	visits int
}

func parentOf(n Node) int64 {
	if n.ParentID == nil {
		return 0
	}
	return *n.ParentID
}

// run 執行查詢並取回最多 maxResults 個 issue ID。
func (b *builder) run(n Node, c Config) ([]int64, bool, error) {
	if b.s.Search == nil {
		b.warn(n.ID, "search_unavailable", "")
		return nil, false, nil
	}
	var ids []int64
	cursor := ""
	for {
		page, err := b.s.Search.Search(b.ctx, b.a, c.Jql, cursor, 1000)
		var query *jql.Error
		switch {
		case errors.As(err, &query):
			b.warn(n.ID, query.Code, query.Detail)
			return nil, false, nil
		case errors.Is(err, search.ErrUnavailable):
			b.warn(n.ID, "search_unavailable", "")
			return nil, false, nil
		case err != nil:
			return nil, false, err
		}
		ids = append(ids, page.IDs...)
		cursor = page.Next
		if cursor == "" {
			return ids, true, nil
		}
		if len(ids) >= maxResults {
			b.warn(n.ID, "generator_truncated", fmt.Sprint(maxResults))
			return ids, true, nil
		}
	}
}

func (b *builder) warn(node int64, code, detail string) {
	b.forest.Warnings = append(b.forest.Warnings, Warning{node, code, detail})
}

// relations 批次取得 frontier 的下層。
func (b *builder) relations(frontier []int64, wanted []string) (map[int64][]edge, error) {
	var links []int64
	for _, r := range wanted {
		if id := linkTypeID(r); id != 0 {
			links = append(links, id)
		}
	}
	rows, err := b.s.Pool.Query(b.ctx, `
		SELECT parent_id AS p, id AS c, 'subtask' AS r FROM issues WHERE $2 AND parent_id = ANY($1)
		UNION ALL SELECT epic_id, id, 'epic' FROM issues WHERE $3 AND epic_id = ANY($1)
		UNION ALL SELECT parent_link_id, id, 'parentLink' FROM issues WHERE $4 AND parent_link_id = ANY($1)
		UNION ALL SELECT source_id, target_id, 'link:' || type_id FROM issue_links WHERE deleted_at IS NULL AND type_id = ANY($5) AND source_id = ANY($1)
		ORDER BY 2`, frontier, slices.Contains(wanted, "subtask"), slices.Contains(wanted, "epic"), slices.Contains(wanted, "parentLink"), links)
	if err != nil {
		return nil, err
	}
	out := map[int64][]edge{}
	var p, c int64
	var r string
	_, err = pgx.ForEachRow(rows, []any{&p, &c, &r}, func() error {
		out[p] = append(out[p], edge{c, r})
		return nil
	})
	return out, err
}

// load 先把可能出現的 issue 全部載入記憶體，避免逐節點查詢。
func (b *builder) load(nodes []Node) error {
	seen := map[int64]bool{}
	var all []int64
	add := func(id int64) bool {
		if seen[id] || len(all) >= maxRows {
			return false
		}
		seen[id] = true
		all = append(all, id)
		return true
	}
	var wanted []string
	for _, n := range nodes {
		var c Config
		if err := json.Unmarshal(n.Config, &c); err != nil {
			return err
		}
		switch n.Kind {
		case "issue":
			add(*n.IssueID)
		case "insert", "filter":
			ids, ok, err := b.run(n, c)
			if err != nil {
				return err
			}
			if n.Kind == "insert" {
				b.found[n.ID] = ids
				for _, id := range ids {
					add(id)
				}
			} else if ok {
				set := make(map[int64]bool, len(ids))
				for _, id := range ids {
					set[id] = true
				}
				b.keep[n.ID] = set
			}
		case "extend":
			wanted = append(wanted, c.Relations...)
		}
		if n.Kind != "issue" && n.Kind != "folder" {
			b.forest.Generators = append(b.forest.Generators, Generator{n.ID, n.ParentID, n.Kind, c})
		}
	}
	for frontier, level := slices.Clone(all), 0; len(wanted) > 0 && len(frontier) > 0 && level < 20; level++ {
		found, err := b.relations(frontier, wanted)
		if err != nil {
			return err
		}
		var next []int64
		for p, list := range found {
			b.edges[p] = list
			for _, e := range list {
				if add(e.child) {
					next = append(next, e.child)
				}
			}
		}
		frontier = next
	}
	issues, err := issue.ByIDs(b.ctx, b.s.Pool, all)
	if err != nil {
		return err
	}
	for _, i := range issues {
		if i.RefOnly || b.a.Perms.Can(i.ProjectID, perm.Browse) {
			b.issues[i.ID] = i
		}
	}
	return nil
}

func (b *builder) item(i issue.Issue) *Item {
	it := &Item{ID: i.ID, Key: i.Key, ProjectKey: i.ProjectKey, Summary: i.Summary, TypeName: i.TypeName, TypeKind: i.TypeKind,
		StatusName: i.StatusName, StatusCategory: i.StatusCategory, ResolutionName: i.ResolutionName, PriorityName: i.PriorityName,
		AssigneeID: i.AssigneeID, AssigneeName: i.AssigneeName, Duedate: i.Duedate, OriginalEstimate: i.OriginalEstimate,
		RemainingEstimate: i.RemainingEstimate, TimeSpent: i.TimeSpent, Labels: i.Labels, RefOnly: i.RefOnly, Restricted: i.Restricted,
		CanEdit: !i.RefOnly && !i.Restricted && !i.Voided && b.a.Perms.Can(i.ProjectID, perm.Edit), UpdatedAt: i.UpdatedAt}
	if i.Restricted {
		it.Summary, it.AssigneeID, it.AssigneeName, it.Labels = "", nil, nil, []string{}
	}
	return it
}

type extend struct {
	relations []string
	left      int
}

// scope 是由祖先層級繼承下來的產生器。
type scope struct {
	extends []extend
	filters []map[int64]bool
	sorts   []Config
}

// level 產生某一層的子節點。nodeID 是手動節點（0＝最上層），issueID 是此層父 issue（0＝非 issue）。
func (b *builder) level(parentRow string, depth int, nodeID int64, manual bool, issueID int64, sc scope, ancestors map[int64]bool) []*tree {
	var groups []Config
	var inserts []Node
	var children []Node
	if manual {
		for _, n := range b.nodes[nodeID] {
			var c Config
			_ = json.Unmarshal(n.Config, &c) // load 已驗證
			switch n.Kind {
			case "issue", "folder":
				children = append(children, n)
			case "insert":
				inserts = append(inserts, n)
			case "extend":
				depthLimit := c.Depth
				if depthLimit == 0 {
					depthLimit = 10
				}
				sc.extends = append(slices.Clip(sc.extends), extend{c.Relations, depthLimit})
			case "filter":
				if set, ok := b.keep[n.ID]; ok {
					sc.filters = append(slices.Clip(sc.filters), set)
				}
			case "sort":
				sc.sorts = append([]Config{c}, sc.sorts...) // 越靠近的排序越優先
			case "group":
				groups = append(groups, c)
			}
		}
	}

	var out []*tree
	present := map[int64]bool{}
	visit := func(i issue.Issue, node *Node, relation string) {
		if b.count >= maxRows || b.visits >= maxVisits {
			b.forest.Truncated = true
			return
		}
		b.visits++
		present[i.ID] = true
		row := &Row{Kind: "issue", ParentID: parentRow, Depth: depth, Relation: relation, Issue: b.item(i)}
		if node != nil {
			row.ID, row.NodeID = fmt.Sprintf("n%d", node.ID), &node.ID
		} else {
			row.ID = fmt.Sprintf("%s/i%d", parentRow, i.ID)
		}
		b.count++
		next := sc
		// 由產生器帶出的層級會消耗展開深度
		if relation != "" && relation != "insert" {
			next.extends = nil
			for _, x := range sc.extends {
				if x.left > 1 {
					next.extends = append(next.extends, extend{x.relations, x.left - 1})
				}
			}
		}
		ancestors[i.ID] = true
		var childNode int64
		if node != nil {
			childNode = node.ID
		}
		t := &tree{row: row, children: b.level(row.ID, depth+1, childNode, node != nil, i.ID, next, ancestors)}
		delete(ancestors, i.ID)
		// 過濾：自己不符合且沒有留下任何子孫才移除
		for _, keep := range sc.filters {
			if !keep[i.ID] && len(t.children) == 0 {
				b.count--
				return
			}
		}
		out = append(out, t)
	}

	for _, n := range children {
		if n.Kind == "folder" {
			id := fmt.Sprintf("n%d", n.ID)
			row := &Row{ID: id, NodeID: &n.ID, Kind: "folder", Title: n.Title, ParentID: parentRow, Depth: depth}
			b.count++
			out = append(out, &tree{row: row, children: b.level(id, depth+1, n.ID, true, 0, sc, ancestors)})
			continue
		}
		i, ok := b.issues[*n.IssueID]
		if !ok {
			// 看不到這張 issue：它的手動子節點上移到目前這層，避免整棵消失
			out = append(out, b.level(parentRow, depth, n.ID, true, 0, sc, ancestors)...)
			continue
		}
		visit(i, &n, "")
	}
	if issueID != 0 {
		for _, e := range b.edges[issueID] {
			if i, ok := b.issues[e.child]; ok && !present[e.child] && !ancestors[e.child] &&
				slices.ContainsFunc(sc.extends, func(x extend) bool { return slices.Contains(x.relations, e.relation) }) {
				visit(i, nil, e.relation)
			}
		}
	}
	for _, n := range inserts {
		for _, id := range b.found[n.ID] {
			if i, ok := b.issues[id]; ok && !present[id] && !ancestors[id] {
				visit(i, nil, "insert")
			}
		}
	}

	for _, c := range sc.sorts {
		sortTrees(out, c)
	}
	for n := len(groups) - 1; n >= 0; n-- {
		out = b.group(out, parentRow, depth, nodeID, groups[n])
	}
	return out
}

func text(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

var priorityOrder = map[string]int{"Highest": 5, "High": 4, "Medium": 3, "Low": 2, "Lowest": 1}

func sortTrees(list []*tree, c Config) {
	value := func(t *tree) (string, bool) {
		i := t.row.Issue
		if i == nil {
			return "", false
		}
		switch c.Field {
		case "key":
			return fmt.Sprintf("%s-%020s", i.ProjectKey, strings.TrimPrefix(i.Key, i.ProjectKey+"-")), true
		case "summary":
			return strings.ToLower(i.Summary), true
		case "priority":
			return fmt.Sprint(priorityOrder[text(i.PriorityName)]), i.PriorityName != nil
		case "status":
			return fmt.Sprint(slices.Index([]string{"todo", "doing", "done"}, i.StatusCategory)) + i.StatusName, true
		case "assignee":
			return text(i.AssigneeName), i.AssigneeName != nil
		case "duedate":
			return text(i.Duedate), i.Duedate != nil
		case "updated":
			return i.UpdatedAt.UTC().Format(time.RFC3339Nano), true
		}
		return fmt.Sprintf("%020d", i.ID), true // created
	}
	// 資料夾維持在前且順序不變；沒有值的排最後
	slices.SortStableFunc(list, func(a, b *tree) int {
		if a.row.Issue == nil || b.row.Issue == nil {
			return cmp.Compare(btoi(a.row.Issue != nil), btoi(b.row.Issue != nil))
		}
		x, okx := value(a)
		y, oky := value(b)
		if okx != oky {
			return cmp.Compare(btoi(!okx), btoi(!oky))
		}
		if c.Desc {
			return strings.Compare(y, x)
		}
		return strings.Compare(x, y)
	})
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// group 把這一層的 issue 收進依欄位值分類的虛擬資料夾。
func (b *builder) group(list []*tree, parentRow string, depth int, nodeID int64, c Config) []*tree {
	var out []*tree
	at := map[string]*tree{}
	for _, t := range list {
		i := t.row.Issue
		if i == nil {
			out = append(out, t)
			continue
		}
		var value string
		switch c.Field {
		case "status":
			value = i.StatusName
		case "assignee":
			value = text(i.AssigneeName)
		case "priority":
			value = text(i.PriorityName)
		case "type":
			value = i.TypeName
		case "project":
			value = i.ProjectKey
		}
		g, ok := at[value]
		if !ok {
			g = &tree{row: &Row{ID: fmt.Sprintf("%s/g%d:%s:%s", parentRow, nodeID, c.Field, value), Kind: "group", Title: value,
				ParentID: parentRow, Depth: depth, Relation: c.Field}}
			at[value] = g
			out = append(out, g)
		}
		deepen(t)
		t.row.ParentID = g.row.ID
		g.children = append(g.children, t)
	}
	return out
}

func deepen(t *tree) {
	t.row.Depth++
	for _, c := range t.children {
		deepen(c)
	}
}

// flatten 前序攤平並計算子樹彙總。回傳子樹中的 issue 集合。
func (b *builder) flatten(t *tree) map[int64]bool {
	b.forest.Rows = append(b.forest.Rows, t.row)
	set := map[int64]bool{}
	if t.row.Issue != nil {
		set[t.row.Issue.ID] = true
	}
	for _, c := range t.children {
		for id := range b.flatten(c) {
			set[id] = true
		}
	}
	if len(t.children) > 0 {
		var sum Totals
		for id := range set {
			i := b.issues[id]
			sum.Count++
			if i.StatusCategory == "done" {
				sum.Done++
			}
			if i.OriginalEstimate != nil {
				sum.OriginalEstimate += *i.OriginalEstimate
			}
			if i.RemainingEstimate != nil {
				sum.RemainingEstimate += *i.RemainingEstimate
			}
			sum.TimeSpent += i.TimeSpent
			if d := i.Duedate; d != nil {
				if sum.MinDue == nil || *d < *sum.MinDue {
					sum.MinDue = d
				}
				if sum.MaxDue == nil || *d > *sum.MaxDue {
					sum.MaxDue = d
				}
			}
		}
		t.row.Totals = &sum
	}
	return set
}

// Forest 計算目前使用者看到的樹。
func (s *Service) Forest(ctx context.Context, a issue.Actor, id int64) (Forest, error) {
	forest := Forest{Rows: []*Row{}, Generators: []Generator{}, Warnings: []Warning{}}
	if _, err := s.Get(ctx, s.Pool, a, id, View); err != nil {
		return forest, err
	}
	nodes, err := loadNodes(ctx, s.Pool, id)
	if err != nil {
		return forest, err
	}
	b := &builder{s: s, ctx: ctx, a: a, nodes: map[int64][]Node{}, issues: map[int64]issue.Issue{}, edges: map[int64][]edge{},
		found: map[int64][]int64{}, keep: map[int64]map[int64]bool{}, forest: &forest}
	for _, n := range nodes {
		b.nodes[parentOf(n)] = append(b.nodes[parentOf(n)], n)
	}
	if err := b.load(nodes); err != nil {
		return forest, err
	}
	for _, t := range b.level("", 0, 0, true, 0, scope{}, map[int64]bool{}) {
		b.flatten(t)
	}
	return forest, nil
}
