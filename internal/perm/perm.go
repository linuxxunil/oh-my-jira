// Package perm 判斷使用者在各專案的權限。每次查詢資料庫，權限異動立即生效。
package perm

import (
	"context"
	"slices"

	"github.com/linuxxunil/oh-my-jira/internal/store"
)

type Permission string

const (
	Browse        Permission = "browse"
	Create        Permission = "create"
	Edit          Permission = "edit"
	Transition    Permission = "transition"
	Assign        Permission = "assign"
	DeleteContent Permission = "delete_content"
	ManageSprints Permission = "manage_sprints"
	Administer    Permission = "administer"
)

var All = []Permission{Browse, Create, Edit, Transition, Assign, DeleteContent, ManageSprints, Administer}

// Set 是一位使用者的權限。Admin 擁有所有專案的全部權限。
type Set struct {
	Admin    bool
	projects map[int64][]Permission
}

// Load 讀取使用者目前的權限。
func Load(ctx context.Context, db store.DBTX, u store.User) (Set, error) {
	s := Set{Admin: u.IsAdmin, projects: map[int64][]Permission{}}
	if s.Admin {
		return s, nil
	}
	rows, err := store.New(db).ProjectPermissions(ctx, u.ID)
	if err != nil {
		return s, err
	}
	for _, r := range rows {
		s.projects[r.ProjectID] = append(s.projects[r.ProjectID], Permission(r.Permission))
	}
	return s, nil
}

func (s Set) Can(projectID int64, p Permission) bool {
	return s.Admin || slices.Contains(s.projects[projectID], p)
}

// Projects 回傳具有該權限的專案 ID。all 為 true 時代表不需過濾（管理員）。
func (s Set) Projects(p Permission) (ids []int64, all bool) {
	if s.Admin {
		return nil, true
	}
	ids = []int64{}
	for id, ps := range s.projects {
		if slices.Contains(ps, p) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids, false
}

// Of 回傳某專案的權限清單。
func (s Set) Of(projectID int64) []Permission {
	if s.Admin {
		return All
	}
	return append([]Permission{}, s.projects[projectID]...)
}
