package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/linuxxunil/oh-my-jira/internal/store"
)

func isNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

func (s *server) adminUsers(w http.ResponseWriter, r *http.Request) error {
	users, err := s.q().ListUsers(r.Context())
	if err != nil {
		return err
	}
	out := make([]userDTO, len(users))
	for i, u := range users {
		out[i] = toUser(u)
	}
	return ok(w, out)
}

func (s *server) adminPlaceholder(w http.ResponseWriter, r *http.Request) error {
	var in struct{ HqUsername, DisplayName string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if strings.TrimSpace(in.HqUsername) == "" || strings.TrimSpace(in.DisplayName) == "" {
		return badRequest("required", "field", "hqUsername")
	}
	u, err := s.Auth.CreatePlaceholder(r.Context(), in.HqUsername, in.DisplayName)
	if err != nil {
		return err
	}
	return ok(w, toUser(u))
}

func (s *server) adminActive(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct{ Active bool }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.Auth.SetActive(r.Context(), id, in.Active); err != nil {
		return err
	}
	return noContent(w)
}

func (s *server) adminSetAdmin(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct{ IsAdmin bool }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if id == currentUser(r).ID && !in.IsAdmin {
		return errCode(http.StatusConflict, "cannot_demote_self")
	}
	if err := s.q().SetUserAdmin(r.Context(), store.SetUserAdminParams{ID: id, IsAdmin: in.IsAdmin}); err != nil {
		return err
	}
	return noContent(w)
}

func (s *server) adminHQMapping(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct{ HqUsername string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	kept, err := s.Auth.MapHQ(r.Context(), id, in.HqUsername)
	if err != nil {
		return err
	}
	return ok(w, map[string]int64{"id": kept})
}

func (s *server) listGroups(w http.ResponseWriter, r *http.Request) error {
	groups, err := s.q().ListGroups(r.Context())
	if err != nil {
		return err
	}
	return ok(w, groups)
}

func (s *server) createGroup(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Name string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if strings.TrimSpace(in.Name) == "" {
		return badRequest("required", "field", "name")
	}
	g, err := s.q().CreateGroup(r.Context(), strings.TrimSpace(in.Name))
	if err != nil {
		return err
	}
	return ok(w, g)
}

func (s *server) groupMember(add bool) handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		gid, err := pathID(r, "id")
		if err != nil {
			return err
		}
		uid, err := pathID(r, "userId")
		if err != nil {
			return err
		}
		if add {
			err = s.q().AddGroupMember(r.Context(), store.AddGroupMemberParams{GroupID: gid, UserID: uid})
		} else {
			err = s.q().RemoveGroupMember(r.Context(), store.RemoveGroupMemberParams{GroupID: gid, UserID: uid})
		}
		if err != nil {
			return err
		}
		return noContent(w)
	}
}
