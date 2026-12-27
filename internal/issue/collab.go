package issue

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/linuxxunil/oh-my-jira/internal/notify"
	"github.com/linuxxunil/oh-my-jira/internal/perm"
)

const MaxAttachment = 50 << 20

var (
	ErrTooLarge = errors.New("attachment_too_large")
	ErrEmpty    = errors.New("empty_content")
)

type Comment struct {
	ID         int64     `json:"id"`
	AuthorID   *int64    `json:"authorId"`
	AuthorName *string   `json:"authorName"`
	Body       string    `json:"body"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

type Attachment struct {
	ID         int64     `json:"id"`
	AuthorID   *int64    `json:"authorId"`
	AuthorName *string   `json:"authorName"`
	Filename   string    `json:"filename"`
	Size       int64     `json:"size"`
	Mime       string    `json:"mime"`
	CreatedAt  time.Time `json:"createdAt"`
}

type Worklog struct {
	ID         int64     `json:"id"`
	AuthorID   *int64    `json:"authorId"`
	AuthorName *string   `json:"authorName"`
	Seconds    int       `json:"seconds"`
	StartedAt  time.Time `json:"startedAt"`
	Comment    string    `json:"comment"`
}

type Link struct {
	ID         int64  `json:"id"`
	Label      string `json:"label"`
	Key        string `json:"key"`
	Summary    string `json:"summary"`
	StatusName string `json:"statusName"`
	RefOnly    bool   `json:"refOnly"`
}

type RemoteLink struct {
	ID    int64  `json:"id"`
	URL   string `json:"url"`
	Title string `json:"title"`
}

type Extras struct {
	Comments    []Comment    `json:"comments"`
	Attachments []Attachment `json:"attachments"`
	Worklogs    []Worklog    `json:"worklogs"`
	Links       []Link       `json:"links"`
	RemoteLinks []RemoteLink `json:"remoteLinks"`
	Watchers    int          `json:"watchers"`
	Watching    bool         `json:"watching"`
	Votes       int          `json:"votes"`
	Voted       bool         `json:"voted"`
}

func collect[T any](ctx context.Context, s *Service, query string, scan func(pgx.CollectableRow) (T, error), args ...any) ([]T, error) {
	rows, err := s.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, scan)
	if out == nil {
		out = []T{}
	}
	return out, err
}

func (s *Service) Comments(ctx context.Context, issueID int64) ([]Comment, error) {
	return collect(ctx, s, `SELECT c.id, c.author_id, u.display_name, c.body, c.created_at, c.updated_at
		FROM comments c LEFT JOIN users u ON u.id=c.author_id WHERE c.issue_id=$1 AND c.deleted_at IS NULL ORDER BY c.id`,
		pgx.RowToStructByPos[Comment], issueID)
}

// Extras 回傳 issue 的附屬內容。連結只列出使用者可瀏覽的對象。
func (s *Service) Extras(ctx context.Context, a Actor, issueID int64) (Extras, error) {
	var x Extras
	var err error
	if x.Comments, err = s.Comments(ctx, issueID); err != nil {
		return x, err
	}
	if x.Attachments, err = collect(ctx, s, `SELECT f.id, f.author_id, u.display_name, f.filename, f.size, f.mime, f.created_at
		FROM attachments f LEFT JOIN users u ON u.id=f.author_id WHERE f.issue_id=$1 AND f.deleted_at IS NULL ORDER BY f.id`,
		pgx.RowToStructByPos[Attachment], issueID); err != nil {
		return x, err
	}
	if x.Worklogs, err = collect(ctx, s, `SELECT w.id, w.author_id, u.display_name, w.seconds, w.started_at, w.comment
		FROM worklogs w LEFT JOIN users u ON u.id=w.author_id WHERE w.issue_id=$1 AND w.deleted_at IS NULL ORDER BY w.started_at, w.id`,
		pgx.RowToStructByPos[Worklog], issueID); err != nil {
		return x, err
	}
	ids, all := a.Perms.Projects(perm.Browse)
	if x.Links, err = collect(ctx, s, `SELECT l.id, CASE WHEN l.source_id=$1 THEN t.outward ELSE t.inward END, i.key, i.summary, st.name, i.ref_only
		FROM issue_links l JOIN link_types t ON t.id=l.type_id
		JOIN issues i ON i.id = CASE WHEN l.source_id=$1 THEN l.target_id ELSE l.source_id END
		JOIN statuses st ON st.id=i.status_id
		WHERE (l.source_id=$1 OR l.target_id=$1) AND l.deleted_at IS NULL AND ($3 OR i.project_id = ANY($2) OR i.ref_only) ORDER BY 2, i.key`,
		pgx.RowToStructByPos[Link], issueID, ids, all); err != nil {
		return x, err
	}
	if x.RemoteLinks, err = collect(ctx, s, `SELECT id, url, title FROM remote_links WHERE issue_id=$1 AND deleted_at IS NULL ORDER BY id`,
		pgx.RowToStructByPos[RemoteLink], issueID); err != nil {
		return x, err
	}
	err = s.Pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM watchers WHERE issue_id=$1), EXISTS(SELECT 1 FROM watchers WHERE issue_id=$1 AND user_id=$2),
		(SELECT count(*) FROM votes WHERE issue_id=$1), EXISTS(SELECT 1 FROM votes WHERE issue_id=$1 AND user_id=$2)`,
		issueID, a.User.ID).Scan(&x.Watchers, &x.Watching, &x.Votes, &x.Voted)
	return x, err
}

// mutate 在交易中修改附屬內容：鎖定 issue、寫歷史、遞增版本。
func (s *Service) mutate(ctx context.Context, a Actor, issueID int64, need perm.Permission, fn func(pgx.Tx, Issue) ([]Item, []notify.Event, error)) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		i, err := editable(ctx, tx, a, issueID, need)
		if err != nil {
			return err
		}
		items, events, err := fn(tx, i)
		if err != nil {
			return err
		}
		if len(items) == 0 {
			return nil
		}
		if err := touch(ctx, tx, issueID); err != nil {
			return err
		}
		if err := record(ctx, tx, issueID, a, items); err != nil {
			return err
		}
		return notify.Emit(ctx, tx, a.User.ID, a.Source, issueID, events...)
	})
}

// own 檢查內容是否為本人的，否則需要指定權限。
func own(a Actor, projectID int64, author *int64, need perm.Permission) error {
	if (author != nil && *author == a.User.ID) || a.Perms.Can(projectID, need) {
		return nil
	}
	return ErrForbidden
}

func (s *Service) AddComment(ctx context.Context, a Actor, issueID int64, body string) (int64, error) {
	if strings.TrimSpace(body) == "" {
		return 0, ErrEmpty
	}
	var id int64
	err := s.mutate(ctx, a, issueID, perm.Browse, func(tx pgx.Tx, i Issue) ([]Item, []notify.Event, error) {
		// 能留言的條件：可建立或編輯 issue（檢視者只能看）
		if !a.Perms.Can(i.ProjectID, perm.Create) && !a.Perms.Can(i.ProjectID, perm.Edit) {
			return nil, nil, ErrForbidden
		}
		if err := tx.QueryRow(ctx, `INSERT INTO comments (issue_id, author_id, body) VALUES ($1,$2,$3) RETURNING id`, issueID, a.User.ID, body).Scan(&id); err != nil {
			return nil, nil, err
		}
		mentioned, err := notify.Mentions(ctx, tx, body)
		if err != nil {
			return nil, nil, err
		}
		return []Item{{Field: "comment", To: id, ToText: body}},
			[]notify.Event{{Kind: "commented"}, {Kind: "mentioned", Users: mentioned}}, nil
	})
	return id, err
}

func (s *Service) EditComment(ctx context.Context, a Actor, issueID, commentID int64, body string) error {
	if strings.TrimSpace(body) == "" {
		return ErrEmpty
	}
	return s.mutate(ctx, a, issueID, perm.Browse, func(tx pgx.Tx, i Issue) ([]Item, []notify.Event, error) {
		var author *int64
		var old string
		err := tx.QueryRow(ctx, `SELECT author_id, body FROM comments WHERE id=$1 AND issue_id=$2 AND deleted_at IS NULL FOR UPDATE`, commentID, issueID).Scan(&author, &old)
		if isNoRows(err) {
			return nil, nil, ErrNotFound
		}
		if err != nil {
			return nil, nil, err
		}
		if err := own(a, i.ProjectID, author, perm.Administer); err != nil {
			return nil, nil, err
		}
		if old == body {
			return nil, nil, nil
		}
		if _, err := tx.Exec(ctx, `UPDATE comments SET body=$2, updated_at=now() WHERE id=$1`, commentID, body); err != nil {
			return nil, nil, err
		}
		fresh, err := newMentions(ctx, tx, old, body)
		if err != nil {
			return nil, nil, err
		}
		return []Item{{Field: "comment", From: commentID, To: commentID, FromText: old, ToText: body}},
			[]notify.Event{{Kind: "mentioned", Users: fresh}}, nil
	})
}

// 可刪除的附屬內容。刪除只做標記，同步時由人確認是否刪總部資料。
var deletable = map[string]struct{ table, author, text string }{
	"comment":    {"comments", "author_id", "body"},
	"attachment": {"attachments", "author_id", "filename"},
	"worklog":    {"worklogs", "author_id", "seconds::text"},
	"link":       {"issue_links", "NULL::bigint", "id::text"},
	"remoteLink": {"remote_links", "NULL::bigint", "url"},
}

// Delete 刪除附屬內容。本人或具刪除權限者可刪；連結需要編輯權限。
func (s *Service) Delete(ctx context.Context, a Actor, issueID int64, kind string, id int64) error {
	d, ok := deletable[kind]
	if !ok {
		return ErrNotFound
	}
	return s.mutate(ctx, a, issueID, perm.Browse, func(tx pgx.Tx, i Issue) ([]Item, []notify.Event, error) {
		where := `issue_id=$2`
		if kind == "link" {
			where = `(source_id=$2 OR target_id=$2)`
		}
		var author *int64
		var text string
		err := tx.QueryRow(ctx, fmt.Sprintf(`SELECT %s, %s FROM %s WHERE id=$1 AND %s AND deleted_at IS NULL FOR UPDATE`, d.author, d.text, d.table, where), id, issueID).Scan(&author, &text)
		if isNoRows(err) {
			return nil, nil, ErrNotFound
		}
		if err != nil {
			return nil, nil, err
		}
		need := perm.DeleteContent
		if kind == "link" || kind == "remoteLink" {
			need = perm.Edit
		}
		if err := own(a, i.ProjectID, author, need); err != nil {
			return nil, nil, err
		}
		if _, err := tx.Exec(ctx, fmt.Sprintf(`UPDATE %s SET deleted_at=now(), deleted_by=$2 WHERE id=$1`, d.table), id, a.User.ID); err != nil {
			return nil, nil, err
		}
		if kind == "worklog" {
			if _, err := tx.Exec(ctx, `UPDATE issues SET time_spent = (SELECT coalesce(sum(seconds),0) FROM worklogs WHERE issue_id=$1 AND deleted_at IS NULL) WHERE id=$1`, issueID); err != nil {
				return nil, nil, err
			}
		}
		return []Item{{Field: kind, From: id, FromText: text}}, nil, nil
	})
}

// AddAttachment 把檔案寫到附件目錄（檔案寫入後不再改寫）。
func (s *Service) AddAttachment(ctx context.Context, a Actor, issueID int64, filename string, r io.Reader) (int64, error) {
	filename = filepath.Base(strings.ReplaceAll(filename, "\\", "/"))
	filename = strings.Map(func(c rune) rune {
		if c < 32 || c == 127 {
			return -1
		}
		return c
	}, filename)
	if filename == "" || filename == "." || filename == "/" || len(filename) > 250 {
		return 0, &FieldError{"invalid_value", "filename"}
	}
	name := make([]byte, 16)
	if _, err := rand.Read(name); err != nil {
		return 0, err
	}
	rel := filepath.Join(time.Now().Format("2006/01"), hex.EncodeToString(name))
	full := filepath.Join(s.Files, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		return 0, err
	}
	f, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return 0, err
	}
	keep := false
	defer func() {
		f.Close()
		if !keep {
			os.Remove(full)
		}
	}()
	size, err := io.Copy(f, io.LimitReader(r, MaxAttachment+1))
	if err != nil {
		return 0, err
	}
	if size > MaxAttachment {
		return 0, ErrTooLarge
	}
	head := make([]byte, 512)
	n, _ := f.ReadAt(head, 0)
	mime := http.DetectContentType(head[:n])
	if err := f.Sync(); err != nil {
		return 0, err
	}
	var id int64
	err = s.mutate(ctx, a, issueID, perm.Browse, func(tx pgx.Tx, i Issue) ([]Item, []notify.Event, error) {
		if !a.Perms.Can(i.ProjectID, perm.Create) && !a.Perms.Can(i.ProjectID, perm.Edit) {
			return nil, nil, ErrForbidden
		}
		if err := tx.QueryRow(ctx, `INSERT INTO attachments (issue_id, author_id, filename, size, mime, path) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
			issueID, a.User.ID, filename, size, mime, rel).Scan(&id); err != nil {
			return nil, nil, err
		}
		return []Item{{Field: "attachment", To: id, ToText: filename}}, []notify.Event{{Kind: "updated"}}, nil
	})
	keep = err == nil
	return id, err
}

// OpenAttachment 檢查瀏覽權限後開啟檔案。
func (s *Service) OpenAttachment(ctx context.Context, a Actor, id int64) (Attachment, *os.File, error) {
	var f Attachment
	var path string
	var projectID int64
	err := s.Pool.QueryRow(ctx, `SELECT f.id, f.filename, f.size, f.mime, f.created_at, f.path, i.project_id
		FROM attachments f JOIN issues i ON i.id=f.issue_id WHERE f.id=$1 AND f.deleted_at IS NULL`, id).
		Scan(&f.ID, &f.Filename, &f.Size, &f.Mime, &f.CreatedAt, &path, &projectID)
	if isNoRows(err) || (err == nil && !a.Perms.Can(projectID, perm.Browse)) {
		return f, nil, ErrNotFound
	}
	if err != nil {
		return f, nil, err
	}
	file, err := os.Open(filepath.Join(s.Files, path))
	return f, file, err
}

// ParseDuration 解析 Jira 時間格式（1w 2d 3h 4m；一天 8 小時、一週 5 天）。
func ParseDuration(s string) (int, error) {
	bad := &FieldError{"invalid_duration", "timeSpent"}
	units := map[byte]int{'w': 5 * 8 * 3600, 'd': 8 * 3600, 'h': 3600, 'm': 60}
	total := 0
	for _, part := range strings.Fields(strings.ToLower(s)) {
		unit, ok := units[part[len(part)-1]]
		n, err := strconv.ParseFloat(part[:len(part)-1], 64)
		if !ok || err != nil || n < 0 || n > 10000 {
			return 0, bad
		}
		total += int(n * float64(unit))
	}
	if total <= 0 || total > 1<<30 {
		return 0, bad
	}
	return total, nil
}

// AddWorklog 記錄工時，並扣減剩餘估計。
func (s *Service) AddWorklog(ctx context.Context, a Actor, issueID int64, timeSpent string, started time.Time, comment string) (int64, error) {
	seconds, err := ParseDuration(timeSpent)
	if err != nil {
		return 0, err
	}
	if started.IsZero() {
		started = time.Now()
	}
	var id int64
	err = s.mutate(ctx, a, issueID, perm.Edit, func(tx pgx.Tx, i Issue) ([]Item, []notify.Event, error) {
		if err := tx.QueryRow(ctx, `INSERT INTO worklogs (issue_id, author_id, seconds, started_at, comment) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
			issueID, a.User.ID, seconds, started, comment).Scan(&id); err != nil {
			return nil, nil, err
		}
		if _, err := tx.Exec(ctx, `UPDATE issues SET time_spent = time_spent + $2,
			remaining_estimate = CASE WHEN remaining_estimate IS NULL THEN NULL ELSE greatest(remaining_estimate - $2, 0) END WHERE id=$1`, issueID, seconds); err != nil {
			return nil, nil, err
		}
		return []Item{{Field: "worklog", To: id, ToText: timeSpent}}, []notify.Event{{Kind: "updated"}}, nil
	})
	return id, err
}

// AddLink 建立 issue 連結。outward 為 true 表示「本 issue <outward> 目標」。
func (s *Service) AddLink(ctx context.Context, a Actor, issueID, typeID int64, targetKey string, outward bool) error {
	return s.mutate(ctx, a, issueID, perm.Edit, func(tx pgx.Tx, i Issue) ([]Item, []notify.Event, error) {
		target, err := Find(ctx, tx, targetKey)
		if err != nil {
			return nil, nil, err
		}
		t, err := byID(ctx, tx, target)
		if err != nil {
			return nil, nil, err
		}
		if !a.Perms.Can(t.ProjectID, perm.Browse) {
			return nil, nil, ErrNotFound
		}
		if target == issueID {
			return nil, nil, &FieldError{"invalid_value", "key"}
		}
		src, dst := issueID, target
		if !outward {
			src, dst = target, issueID
		}
		var label string
		err = tx.QueryRow(ctx, `SELECT CASE WHEN $2 THEN outward ELSE inward END FROM link_types WHERE id=$1`, typeID, outward).Scan(&label)
		if isNoRows(err) {
			return nil, nil, &FieldError{"invalid_value", "typeId"}
		}
		if err != nil {
			return nil, nil, err
		}
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO issue_links (type_id, source_id, target_id) VALUES ($1,$2,$3) RETURNING id`, typeID, src, dst).Scan(&id); err != nil {
			return nil, nil, err
		}
		if err := touch(ctx, tx, target); err != nil {
			return nil, nil, err
		}
		return []Item{{Field: "link", To: id, ToText: label + " " + t.Key}}, []notify.Event{{Kind: "updated"}}, nil
	})
}

func (s *Service) AddRemoteLink(ctx context.Context, a Actor, issueID int64, link, title string) error {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return &FieldError{"invalid_value", "url"}
	}
	if strings.TrimSpace(title) == "" {
		title = u.String()
	}
	return s.mutate(ctx, a, issueID, perm.Edit, func(tx pgx.Tx, _ Issue) ([]Item, []notify.Event, error) {
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO remote_links (issue_id, url, title) VALUES ($1,$2,$3) RETURNING id`, issueID, u.String(), title).Scan(&id); err != nil {
			return nil, nil, err
		}
		return []Item{{Field: "remoteLink", To: id, ToText: title}}, []notify.Event{{Kind: "updated"}}, nil
	})
}

// Watch 加入或移除關注者。替他人設定需要編輯權限。
func (s *Service) Watch(ctx context.Context, a Actor, issueID, userID int64, watch bool) error {
	i, err := byID(ctx, s.Pool, issueID)
	if err != nil {
		return err
	}
	if !a.Perms.Can(i.ProjectID, perm.Browse) {
		return ErrNotFound
	}
	if userID != a.User.ID && !a.Perms.Can(i.ProjectID, perm.Edit) {
		return ErrForbidden
	}
	if watch {
		_, err = s.Pool.Exec(ctx, `INSERT INTO watchers VALUES ($1,$2) ON CONFLICT DO NOTHING`, issueID, userID)
	} else {
		_, err = s.Pool.Exec(ctx, `DELETE FROM watchers WHERE issue_id=$1 AND user_id=$2`, issueID, userID)
	}
	return err
}

// Vote 只能為自己投票，回報人不能投自己的 issue。
func (s *Service) Vote(ctx context.Context, a Actor, issueID int64, vote bool) error {
	i, err := byID(ctx, s.Pool, issueID)
	if err != nil {
		return err
	}
	if !a.Perms.Can(i.ProjectID, perm.Browse) {
		return ErrNotFound
	}
	if i.ReporterID != nil && *i.ReporterID == a.User.ID && vote {
		return ErrOwnVote
	}
	if vote {
		_, err = s.Pool.Exec(ctx, `INSERT INTO votes VALUES ($1,$2) ON CONFLICT DO NOTHING`, issueID, a.User.ID)
	} else {
		_, err = s.Pool.Exec(ctx, `DELETE FROM votes WHERE issue_id=$1 AND user_id=$2`, issueID, a.User.ID)
	}
	return err
}
