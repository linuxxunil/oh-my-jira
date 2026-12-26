package api

import (
	"net/http"
	"slices"
	"time"

	"github.com/linuxxunil/oh-my-jira/internal/notify"
)

func (s *server) notifications(w http.ResponseWriter, r *http.Request) error {
	type item struct {
		ID      int64      `json:"id"`
		Event   string     `json:"event"`
		Key     string     `json:"key"`
		Summary string     `json:"summary"`
		Actor   *string    `json:"actor"`
		At      time.Time  `json:"at"`
		ReadAt  *time.Time `json:"readAt"`
	}
	ids, all := currentPerms(r).Projects("browse")
	items, err := list[item](s, r, `SELECT n.id, n.event, i.key, i.summary, a.display_name, n.created_at, n.read_at
		FROM notifications n JOIN issues i ON i.id=n.issue_id LEFT JOIN users a ON a.id=n.actor_id
		WHERE n.user_id=$1 AND n.in_app AND ($3 OR i.project_id = ANY($2)) ORDER BY n.id DESC LIMIT 50`, currentUser(r).ID, ids, all)
	if err != nil {
		return err
	}
	unread := 0
	for _, i := range items {
		if i.ReadAt == nil {
			unread++
		}
	}
	return ok(w, map[string]any{"items": items, "unread": unread})
}

func (s *server) readNotifications(w http.ResponseWriter, r *http.Request) error {
	_, err := s.Pool.Exec(r.Context(), `UPDATE notifications SET read_at=now() WHERE user_id=$1 AND read_at IS NULL`, currentUser(r).ID)
	return done(w, err)
}

type pref struct {
	Event string `json:"event"`
	Email bool   `json:"email"`
	InApp bool   `json:"inApp"`
}

func (s *server) getPrefs(w http.ResponseWriter, r *http.Request) error {
	saved, err := list[pref](s, r, `SELECT event, email, in_app FROM notify_prefs WHERE user_id=$1`, currentUser(r).ID)
	if err != nil {
		return err
	}
	out := []pref{}
	for _, e := range notify.Events {
		p := pref{e, true, true}
		if i := slices.IndexFunc(saved, func(x pref) bool { return x.Event == e }); i >= 0 {
			p = saved[i]
		}
		out = append(out, p)
	}
	return ok(w, out)
}

func (s *server) putPrefs(w http.ResponseWriter, r *http.Request) error {
	var in []pref
	if err := readJSON(r, &in); err != nil {
		return err
	}
	for _, p := range in {
		if !slices.Contains(notify.Events, p.Event) {
			return badRequest("invalid_value", "field", "event")
		}
		if _, err := s.Pool.Exec(r.Context(), `INSERT INTO notify_prefs (user_id, event, email, in_app) VALUES ($1,$2,$3,$4)
			ON CONFLICT (user_id, event) DO UPDATE SET email=EXCLUDED.email, in_app=EXCLUDED.in_app`, currentUser(r).ID, p.Event, p.Email, p.InApp); err != nil {
			return err
		}
	}
	return noContent(w)
}
