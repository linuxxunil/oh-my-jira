package api

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/linuxxunil/oh-my-jira/internal/agile"
	"github.com/linuxxunil/oh-my-jira/internal/issue"
	"github.com/linuxxunil/oh-my-jira/internal/perm"
)

// withID 解析路徑中的 {id}。
func (s *server) withID(fn func(w http.ResponseWriter, r *http.Request, id int64) error) handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r, "id")
		if err != nil {
			return err
		}
		return fn(w, r, id)
	}
}

func (s *server) listBoards(w http.ResponseWriter, r *http.Request) error {
	boards, err := s.Agile.List(r.Context(), actor(r))
	if err != nil {
		return err
	}
	return ok(w, boards)
}

func (s *server) createBoard(w http.ResponseWriter, r *http.Request) error {
	var in agile.CreateInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	id, err := s.Agile.Create(r.Context(), actor(r), in)
	if err != nil {
		return err
	}
	return ok(w, map[string]int64{"id": id})
}

func (s *server) getBoard(w http.ResponseWriter, r *http.Request, id int64) error {
	var quick []int
	for _, q := range r.URL.Query()["quick"] {
		if n, err := strconv.Atoi(q); err == nil {
			quick = append(quick, n)
		}
	}
	v, err := s.Agile.View(r.Context(), actor(r), id, quick)
	if err != nil {
		return err
	}
	return ok(w, v)
}

func (s *server) updateBoard(w http.ResponseWriter, r *http.Request, id int64) error {
	var in agile.UpdateInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	return done(w, s.Agile.Update(r.Context(), actor(r), id, in))
}

func (s *server) deleteBoard(w http.ResponseWriter, r *http.Request, id int64) error {
	return done(w, s.Agile.Delete(r.Context(), actor(r), id))
}

func (s *server) getBacklog(w http.ResponseWriter, r *http.Request, id int64) error {
	v, err := s.Agile.Backlog(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	return ok(w, v)
}

// schedule 調整單一 issue 的排序與 sprint。sprint 欄位省略表示不變，null 表示 backlog。
func (s *server) schedule(w http.ResponseWriter, r *http.Request, i issue.Issue) error {
	var in struct {
		Sprint    json.RawMessage
		BeforeKey string
		AfterKey  string
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	change := issue.Schedule{BeforeKey: in.BeforeKey, AfterKey: in.AfterKey}
	if in.Sprint != nil {
		change.SetSprint = true
		if err := json.Unmarshal(in.Sprint, &change.SprintID); err != nil {
			return badRequest("invalid_value", "field", "sprint")
		}
		if change.SprintID != nil && !currentPerms(r).Can(i.ProjectID, perm.Edit) {
			return errForbidden
		}
	}
	return done(w, s.Issues.Reschedule(r.Context(), actor(r), i.ID, change))
}

func (s *server) burndown(w http.ResponseWriter, r *http.Request, id int64) error {
	v, err := s.Agile.Burndown(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	return ok(w, v)
}

func (s *server) createSprint(w http.ResponseWriter, r *http.Request, board int64) error {
	var in agile.SprintInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	id, err := s.Agile.CreateSprint(r.Context(), actor(r), board, in)
	if err != nil {
		return err
	}
	return ok(w, map[string]int64{"id": id})
}

func (s *server) updateSprint(w http.ResponseWriter, r *http.Request, id int64) error {
	var in agile.SprintInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	return done(w, s.Agile.UpdateSprint(r.Context(), actor(r), id, in))
}

func (s *server) startSprint(w http.ResponseWriter, r *http.Request, id int64) error {
	var in agile.SprintInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	return done(w, s.Agile.Start(r.Context(), actor(r), id, in.StartAt, in.EndAt))
}

func (s *server) completeSprint(w http.ResponseWriter, r *http.Request, id int64) error {
	var in agile.CompleteInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	return done(w, s.Agile.Complete(r.Context(), actor(r), id, in))
}

func (s *server) deleteSprint(w http.ResponseWriter, r *http.Request, id int64) error {
	return done(w, s.Agile.DeleteSprint(r.Context(), actor(r), id))
}

func (s *server) versionProgress(w http.ResponseWriter, r *http.Request) error {
	p, err := s.projectFor(r.Context(), r, perm.Browse)
	if err != nil {
		return err
	}
	list, err := s.Agile.Versions(r.Context(), p.ID)
	if err != nil {
		return err
	}
	return ok(w, list)
}

func (s *server) releaseVersion(w http.ResponseWriter, r *http.Request) error {
	p, err := s.projectFor(r.Context(), r, perm.Administer)
	if err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		ReleaseDate string
		MoveTo      json.RawMessage
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	return done(w, s.Agile.Release(r.Context(), actor(r), p.ID, id, in.ReleaseDate, in.MoveTo))
}
