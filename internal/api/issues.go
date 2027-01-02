package api

import (
	"fmt"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/linuxxunil/oh-my-jira/internal/issue"
	"github.com/linuxxunil/oh-my-jira/internal/wiki"
)

func actor(r *http.Request) issue.Actor {
	return issue.Actor{User: currentUser(r), Perms: currentPerms(r), Source: "user"}
}

// issueFor 取得網址中 key 指定且使用者可瀏覽的 issue。
func (s *server) issueFor(r *http.Request) (issue.Issue, error) {
	return s.Issues.Get(r.Context(), actor(r), chi.URLParam(r, "key"))
}

func (s *server) createIssue(w http.ResponseWriter, r *http.Request) error {
	var in issue.CreateInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	i, err := s.Issues.Create(r.Context(), actor(r), in)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, i)
	return nil
}

func (s *server) getIssue(w http.ResponseWriter, r *http.Request) error {
	i, err := s.issueFor(r)
	if err != nil {
		return err
	}
	extras, err := s.Issues.Extras(r.Context(), actor(r), i.ID)
	if err != nil {
		return err
	}
	type ref struct {
		Key        string `json:"key"`
		Summary    string `json:"summary"`
		TypeKind   string `json:"typeKind"`
		StatusName string `json:"statusName"`
		Relation   string `json:"relation"`
		RefOnly    bool   `json:"refOnly"`
		Restricted bool   `json:"restricted"`
	}
	ids, all := currentPerms(r).Projects("browse")
	related := func(query string) ([]ref, error) {
		return list[ref](s, r, `WITH me AS (SELECT * FROM issues WHERE id=$1)
			SELECT o.key, CASE WHEN o.restricted THEN '' ELSE o.summary END, t.kind, st.name, x.relation, o.ref_only, o.restricted FROM (`+query+`) x
			JOIN issues o ON o.id=x.id JOIN issue_types t ON t.id=o.type_id JOIN statuses st ON st.id=o.status_id
			WHERE $3 OR o.project_id = ANY($2) OR o.ref_only ORDER BY x.relation, o.key`, i.ID, ids, all)
	}
	parents, err := related(`SELECT parent_id AS id, 'parent' AS relation FROM me WHERE parent_id IS NOT NULL
		UNION ALL SELECT epic_id, 'epic' FROM me WHERE epic_id IS NOT NULL
		UNION ALL SELECT parent_link_id, 'parentLink' FROM me WHERE parent_link_id IS NOT NULL`)
	if err != nil {
		return err
	}
	children, err := related(`SELECT id, 'subtask' AS relation FROM issues WHERE parent_id=$1
		UNION ALL SELECT id, 'epic' FROM issues WHERE epic_id=$1
		UNION ALL SELECT id, 'parentLink' FROM issues WHERE parent_link_id=$1`)
	if err != nil {
		return err
	}
	transitions, err := s.Issues.Transitions(r.Context(), actor(r), i)
	if err != nil {
		return err
	}
	return ok(w, map[string]any{"transitions": transitions, "issue": i, "extras": extras, "parents": parents, "children": children,
		"permissions": currentPerms(r).Of(i.ProjectID)})
}

func (s *server) updateIssue(w http.ResponseWriter, r *http.Request) error {
	i, err := s.issueFor(r)
	if err != nil {
		return err
	}
	var in issue.UpdateInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	out, err := s.Issues.Update(r.Context(), actor(r), i.ID, in)
	if err != nil {
		return err
	}
	return ok(w, out)
}

// deleteIssue 一律拒絕：issue 任何人都不能刪除。
func (s *server) deleteIssue(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.issueFor(r); err != nil {
		return err
	}
	return errCode(http.StatusMethodNotAllowed, "issue_not_deletable")
}

// onIssue 包裝需要先取得 issue 的處理函式。
func (s *server) onIssue(fn func(w http.ResponseWriter, r *http.Request, i issue.Issue) error) http.HandlerFunc {
	return h(func(w http.ResponseWriter, r *http.Request) error {
		i, err := s.issueFor(r)
		if err != nil {
			return err
		}
		return fn(w, r, i)
	})
}

func created(w http.ResponseWriter, id int64, err error) error {
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
	return nil
}

func done(w http.ResponseWriter, err error) error {
	if err != nil {
		return err
	}
	return noContent(w)
}

func (s *server) addComment(w http.ResponseWriter, r *http.Request, i issue.Issue) error {
	var in struct{ Body string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	id, err := s.Issues.AddComment(r.Context(), actor(r), i.ID, in.Body)
	return created(w, id, err)
}

func (s *server) editComment(w http.ResponseWriter, r *http.Request, i issue.Issue) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct{ Body string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	return done(w, s.Issues.EditComment(r.Context(), actor(r), i.ID, id, in.Body))
}

func (s *server) deleteContent(kind string) func(http.ResponseWriter, *http.Request, issue.Issue) error {
	return func(w http.ResponseWriter, r *http.Request, i issue.Issue) error {
		id, err := pathID(r, "id")
		if err != nil {
			return err
		}
		return done(w, s.Issues.Delete(r.Context(), actor(r), i.ID, kind, id))
	}
}

func (s *server) addAttachment(w http.ResponseWriter, r *http.Request, i issue.Issue) error {
	r.Body = http.MaxBytesReader(w, r.Body, issue.MaxAttachment+(1<<20))
	mr, err := r.MultipartReader()
	if err != nil {
		return badRequest("invalid_upload")
	}
	for {
		part, err := mr.NextPart()
		if err != nil {
			return badRequest("invalid_upload")
		}
		if part.FormName() != "file" {
			continue
		}
		id, err := s.Issues.AddAttachment(r.Context(), actor(r), i.ID, part.FileName(), part)
		return created(w, id, err)
	}
}

// getAttachment 只有常見圖片以內嵌方式回應，其他一律下載。
func (s *server) getAttachment(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	meta, file, err := s.Issues.OpenAttachment(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	defer file.Close()
	disposition, contentType := "attachment", "application/octet-stream"
	switch meta.Mime {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		disposition, contentType = "inline", meta.Mime
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": meta.Filename}))
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, "", meta.CreatedAt, file)
	return nil
}

func (s *server) addWorklog(w http.ResponseWriter, r *http.Request, i issue.Issue) error {
	var in struct {
		TimeSpent, Comment string
		StartedAt          *time.Time
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	var started time.Time
	if in.StartedAt != nil {
		started = *in.StartedAt
	}
	id, err := s.Issues.AddWorklog(r.Context(), actor(r), i.ID, in.TimeSpent, started, in.Comment)
	return created(w, id, err)
}

func (s *server) addLink(w http.ResponseWriter, r *http.Request, i issue.Issue) error {
	var in struct {
		TypeID    int64
		TargetKey string
		Outward   bool
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	return done(w, s.Issues.AddLink(r.Context(), actor(r), i.ID, in.TypeID, in.TargetKey, in.Outward))
}

func (s *server) addRemoteLink(w http.ResponseWriter, r *http.Request, i issue.Issue) error {
	var in struct{ URL, Title string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	return done(w, s.Issues.AddRemoteLink(r.Context(), actor(r), i.ID, in.URL, in.Title))
}

func (s *server) watch(on bool) func(http.ResponseWriter, *http.Request, issue.Issue) error {
	return func(w http.ResponseWriter, r *http.Request, i issue.Issue) error {
		return done(w, s.Issues.Watch(r.Context(), actor(r), i.ID, currentUser(r).ID, on))
	}
}

func (s *server) vote(on bool) func(http.ResponseWriter, *http.Request, issue.Issue) error {
	return func(w http.ResponseWriter, r *http.Request, i issue.Issue) error {
		return done(w, s.Issues.Vote(r.Context(), actor(r), i.ID, on))
	}
}

func (s *server) history(w http.ResponseWriter, r *http.Request, i issue.Issue) error {
	changes, err := s.Issues.History(r.Context(), actor(r), i.ID)
	if err != nil {
		return err
	}
	if changes == nil {
		changes = []issue.Change{}
	}
	return ok(w, changes)
}

func (s *server) voidIssue(w http.ResponseWriter, r *http.Request, i issue.Issue) error {
	var in struct{ Voided bool }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	return done(w, s.Issues.Void(r.Context(), actor(r), i.ID, in.Voided))
}

// render 把 wiki markup 轉成已消毒的 HTML，供預覽與顯示。
func (s *server) render(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Texts    []string
		IssueKey string
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if len(in.Texts) > 500 {
		return badRequest("invalid_value", "field", "texts")
	}
	names := map[string]string{}
	users, err := s.q().ListUsers(r.Context())
	if err != nil {
		return err
	}
	for _, u := range users {
		names[strings.ToLower(u.Username)] = u.DisplayName
		if u.HqUsername != nil {
			names[strings.ToLower(*u.HqUsername)] = u.DisplayName
		}
	}
	images := map[string]string{}
	if in.IssueKey != "" {
		i, err := s.Issues.Get(r.Context(), actor(r), in.IssueKey)
		if err != nil {
			return err
		}
		extras, err := s.Issues.Extras(r.Context(), actor(r), i.ID)
		if err != nil {
			return err
		}
		for _, f := range extras.Attachments {
			images[f.Filename] = fmt.Sprintf("/api/attachments/%d", f.ID)
		}
	}
	opts := wiki.Options{
		UserName: func(login string) (string, bool) { n, ok := names[strings.ToLower(login)]; return n, ok },
		Image:    func(name string) (string, bool) { u, ok := images[name]; return u, ok },
	}
	out := make([]string, len(in.Texts))
	for n, text := range in.Texts {
		out[n] = wiki.Render(text, opts)
	}
	return ok(w, out)
}
