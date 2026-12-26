package agile

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/linuxxunil/oh-my-jira/internal/issue"
	"github.com/linuxxunil/oh-my-jira/internal/perm"
)

// Point 是某一時刻起 sprint 的剩餘量。
type Point struct {
	At        time.Time `json:"at"`
	Remaining int       `json:"remaining"`
	Open      int       `json:"open"`
}

type Burndown struct {
	Sprint      Sprint     `json:"sprint"`
	CompletedAt *time.Time `json:"completedAt"`
	Points      []Point    `json:"points"`
}

// Burndown 依序重播 sprint 事件：第一點為開始時的狀態，之後每次變動一點。
// 只計入使用者可瀏覽專案的 issue。
func (s *Service) Burndown(ctx context.Context, a issue.Actor, sprintID int64) (Burndown, error) {
	out := Burndown{Points: []Point{}}
	sp := &out.Sprint
	err := s.Pool.QueryRow(ctx, `SELECT id, board_id, name, goal, state, start_at, end_at, completed_at FROM sprints WHERE id=$1`, sprintID).
		Scan(&sp.ID, &sp.BoardID, &sp.Name, &sp.Goal, &sp.State, &sp.StartAt, &sp.EndAt, &out.CompletedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, ErrNotFound
	}
	if err != nil {
		return out, err
	}
	if _, err := s.Get(ctx, a, sp.BoardID, false); err != nil {
		return out, err
	}
	if sp.StartAt == nil {
		return out, nil
	}
	projects, all := a.Perms.Projects(perm.Browse)
	if projects == nil {
		projects = []int64{}
	}
	rows, err := s.Pool.Query(ctx, `SELECT e.issue_id, e.at, e.present, e.done, e.remaining FROM sprint_events e JOIN issues i ON i.id=e.issue_id
		WHERE e.sprint_id=$1 AND ($2 OR i.project_id = ANY($3)) AND ($4::timestamptz IS NULL OR e.at < $4) ORDER BY e.id`,
		sprintID, all, projects, out.CompletedAt)
	if err != nil {
		return out, err
	}
	type state struct{ open, remaining int }
	states := map[int64]state{}
	var total state
	start := *sp.StartAt
	var id int64
	var at time.Time
	var present, done bool
	var remaining int
	point := func(at time.Time) {
		p := Point{At: at, Remaining: total.remaining, Open: total.open}
		if n := len(out.Points); n > 0 {
			last := out.Points[n-1]
			if last.At.Equal(at) {
				out.Points[n-1] = p
				return
			}
			if last.Remaining == p.Remaining && last.Open == p.Open {
				return
			}
		}
		out.Points = append(out.Points, p)
	}
	started := false
	_, err = pgx.ForEachRow(rows, []any{&id, &at, &present, &done, &remaining}, func() error {
		if !started && at.After(start) {
			point(start)
			started = true
		}
		next := state{}
		if present && !done {
			next = state{1, remaining}
		}
		total.open += next.open - states[id].open
		total.remaining += next.remaining - states[id].remaining
		states[id] = next
		if started {
			point(at)
		}
		return nil
	})
	if !started {
		point(start)
	}
	return out, err
}
