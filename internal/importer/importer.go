// Package importer 把總部資料匯入本系統。對總部只讀不寫。
//
// 重跑是安全的：總部沒有變更且上次完整匯入的 issue 直接略過，附屬資料以總部 ID 去重。
// 本地改過的 issue 不覆蓋（比對與合併屬於同步功能）。
package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/linuxxunil/oh-my-jira/internal/hq"
	"github.com/linuxxunil/oh-my-jira/internal/mail"
)

const lockKey = 0x6f686a494d503031 // 同一時間只跑一個匯入

type Service struct {
	Pool  *pgxpool.Pool
	HQ    *hq.Client
	Token string // 服務權杖
	Files string // 附件目錄
	// Window 是允許執行的時段 HH:MM-HH:MM，空白表示不限。
	Window   string
	Location *time.Location
	Mail     mail.Sender
	OpsEmail string
	// Writer 為 nil 時不能回寫（開發環境一律如此）。
	Writer *hq.Writer
	Env    string
	// VerifiedOps 是已對真實總部實測過的回寫操作；正式環境只執行這些。
	VerifiedOps []string
	// CheckJQL 檢查總部篩選條件本地能否執行；nil 代表不檢查。
	CheckJQL func(context.Context, string) error
	Now      func() time.Time
}

type Count struct {
	OK        int `json:"ok"`
	Unchanged int `json:"unchanged"`
	Skipped   int `json:"skipped"`
	Failed    int `json:"failed"`
	Conflict  int `json:"conflict,omitempty"`
}

// Preview 是範圍估計。
type Preview struct {
	Issues          int   `json:"issues"`
	Attachments     int   `json:"attachments"`
	AttachmentBytes int64 `json:"attachmentBytes"`
}

type Summary struct {
	Counts  map[string]*Count `json:"counts,omitempty"`
	Preview *Preview          `json:"preview,omitempty"`
}

type Run struct {
	ID         int64      `json:"id"`
	Mode       string     `json:"mode"`
	Projects   []string   `json:"projects"`
	Jql        string     `json:"jql"`
	Status     string     `json:"status"`
	CreatedAt  time.Time  `json:"createdAt"`
	FinishedAt *time.Time `json:"finishedAt"`
	Summary    Summary    `json:"summary"`
	Error      string     `json:"error"`
}

var (
	projectKey = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,19}$`)
	orderBy    = regexp.MustCompile(`(?i)\border\s+by\b`)
)

// Scope 組出匯入範圍。未指定 JQL 時為全部未結案加上最近 2 年有更新的已結案 issue。
func Scope(projects []string, jql string) (string, error) {
	if len(projects) == 0 || len(projects) > 50 {
		return "", errors.New("invalid_projects")
	}
	quoted := make([]string, len(projects))
	for i, p := range projects {
		if !projectKey.MatchString(p) {
			return "", errors.New("invalid_projects")
		}
		quoted[i] = `"` + p + `"`
	}
	if jql = strings.TrimSpace(jql); jql == "" {
		jql = "resolution IS EMPTY OR updated >= -104w"
	}
	// 括號必須成對，否則條件可能跑出專案範圍
	depth, quote := 0, rune(0)
	escaped := false
	for _, c := range jql {
		switch {
		case escaped:
			escaped = false
		case c == '\\':
			escaped = true
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '(':
			depth++
		case c == ')':
			if depth--; depth < 0 {
				return "", errors.New("invalid_jql")
			}
		}
	}
	if depth != 0 || quote != 0 || len(jql) > 4000 || orderBy.MatchString(jql) {
		return "", errors.New("invalid_jql")
	}
	return "project in (" + strings.Join(quoted, ",") + ") AND (" + jql + ") ORDER BY created ASC", nil
}

// Request 排入一筆匯入或預覽，由 worker 執行。
func (s *Service) Request(ctx context.Context, userID int64, mode string, projects []string, jql string) (int64, error) {
	if _, err := Scope(projects, jql); err != nil {
		return 0, err
	}
	var id int64
	err := s.Pool.QueryRow(ctx, `INSERT INTO import_runs (mode, projects, jql, requested_by) VALUES ($1,$2,$3,$4) RETURNING id`,
		mode, projects, strings.TrimSpace(jql), userID).Scan(&id)
	return id, err
}

const selectRun = `SELECT id, mode, projects, jql, status, created_at, finished_at, summary, error FROM import_runs`

// Runs 回傳最近的批次。
func (s *Service) Runs(ctx context.Context) ([]Run, error) {
	rows, err := s.Pool.Query(ctx, selectRun+` ORDER BY id DESC LIMIT 20`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Run])
}

type Item struct {
	Kind    string `json:"kind"`
	Key     string `json:"key"`
	Outcome string `json:"outcome"`
	Reason  string `json:"reason"`
}

// Items 回傳某批次略過與失敗的項目。
func (s *Service) Items(ctx context.Context, run int64) ([]Item, error) {
	rows, err := s.Pool.Query(ctx, `SELECT kind, key, outcome, reason FROM import_items WHERE run_id=$1 ORDER BY outcome, id LIMIT 500`, run)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Item])
}

func (s *Service) inWindow() bool {
	if s.Window == "" {
		return true
	}
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	at := now()
	if s.Location != nil {
		at = at.In(s.Location)
	}
	clock := at.Format("15:04")
	from, to, _ := strings.Cut(s.Window, "-")
	if from <= to {
		return clock >= from && clock < to
	}
	return clock >= from || clock < to // 跨午夜
}

var errPaused = errors.New("不在允許的執行時段")

// RunPending 執行排隊中的批次；超出時段或行程中止時保留排隊狀態，下次接續。
func (s *Service) RunPending(ctx context.Context) error {
	if !s.inWindow() {
		return nil
	}
	conn, err := s.Pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, int64(lockKey)).Scan(&locked); err != nil || !locked {
		return err
	}
	defer func() {
		_, _ = conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock($1)`, int64(lockKey))
	}()
	for {
		rows, err := s.Pool.Query(ctx, selectRun+` WHERE status IN ('queued','running') ORDER BY id LIMIT 1`)
		if err != nil {
			return err
		}
		run, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Run])
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		err = s.execute(ctx, run)
		if errors.Is(err, errPaused) || ctx.Err() != nil {
			return nil
		}
		status, message := "done", ""
		if err != nil {
			status, message = "failed", err.Error()
			if errors.Is(err, hq.ErrUnauthorized) {
				message = "unauthorized"
				if s.Mail != nil && s.OpsEmail != "" {
					_ = s.Mail.Send(s.OpsEmail, "總部匯入停止：權杖失效", "總部拒絕服務權杖，匯入已停止。本地資料未變動。請更新權杖後重新執行。")
				}
			}
		}
		if _, err := s.Pool.Exec(ctx, `UPDATE import_runs SET status=$2, error=$3, finished_at=now() WHERE id=$1`, run.ID, status, message); err != nil {
			return err
		}
	}
}

// job 是單一批次的執行狀態。
type job struct {
	*Service
	run    Run
	counts map[string]*Count
	meta   *metadata
	// 本次已處理過的 issue（分頁期間資料變動時避免重複計數）
	seen map[string]bool
	// 只查對照、不更新中繼資料（寫入舊基準內容時）
	lookupOnly bool
}

func (j *job) count(kind string) *Count {
	if j.counts[kind] == nil {
		j.counts[kind] = &Count{}
	}
	return j.counts[kind]
}

// note 記錄需要列在明細的項目。
func (j *job) note(ctx context.Context, kind, key, outcome, reason string) {
	c := j.count(kind)
	switch outcome {
	case "failed":
		c.Failed++
	case "conflict":
		c.Conflict++
	case "done", "planned":
		c.OK++
	default:
		c.Skipped++
	}
	_, _ = j.Pool.Exec(ctx, `INSERT INTO import_items (run_id, kind, key, outcome, reason) VALUES ($1,$2,$3,$4,$5)`,
		j.run.ID, kind, key, outcome, reason)
}

func (j *job) save(ctx context.Context, summary Summary) error {
	raw, err := json.Marshal(summary)
	if err != nil {
		return err
	}
	_, err = j.Pool.Exec(ctx, `UPDATE import_runs SET summary=$2 WHERE id=$1`, j.run.ID, raw)
	return err
}

func (s *Service) execute(ctx context.Context, run Run) error {
	if s.HQ == nil || s.Token == "" {
		return errors.New("hq_not_configured")
	}
	scope, err := Scope(run.Projects, run.Jql)
	if err != nil {
		return err
	}
	if _, err := s.HQ.Myself(ctx, s.Token); err != nil {
		return err
	}
	j := &job{Service: s, run: run, counts: map[string]*Count{}, seen: map[string]bool{}}
	if run.Mode == "preview" {
		return j.preview(ctx, scope)
	}
	// 重新執行同一批次時重新計數
	if _, err := s.Pool.Exec(ctx, `DELETE FROM import_items WHERE run_id=$1 AND outcome<>'done'`, run.ID); err != nil {
		return err
	}
	if _, err := s.Pool.Exec(ctx, `UPDATE import_runs SET status='running' WHERE id=$1`, run.ID); err != nil {
		return err
	}
	// 回寫不更動中繼資料
	if run.Mode == "push" || run.Mode == "push_preview" {
		return j.writeback(ctx)
	}
	if j.meta, err = j.loadMetadata(ctx); err != nil {
		return fmt.Errorf("讀取中繼資料: %w", err)
	}
	if run.Mode == "workflow" {
		if err := j.workflows(ctx); err != nil {
			return err
		}
		return j.save(ctx, Summary{Counts: j.counts})
	}
	for start := 0; ; {
		page, err := s.HQ.Search(ctx, s.Token, scope, start, 100, "updated,security")
		if err != nil {
			return err
		}
		for _, found := range page.Issues {
			if !s.inWindow() {
				_ = j.save(ctx, Summary{Counts: j.counts})
				return errPaused
			}
			if j.seen[found.ID] {
				continue
			}
			j.seen[found.ID] = true
			if err := j.issue(ctx, found); err != nil {
				if errors.Is(err, hq.ErrUnauthorized) || ctx.Err() != nil {
					return err
				}
				j.note(ctx, "issue", found.Key, "failed", err.Error())
			}
		}
		start += len(page.Issues)
		if err := j.save(ctx, Summary{Counts: j.counts}); err != nil {
			return err
		}
		if len(page.Issues) == 0 || start >= page.Total {
			break
		}
	}
	if err := j.agile(ctx); err != nil {
		return err
	}
	return j.save(ctx, Summary{Counts: j.counts})
}

func (j *job) preview(ctx context.Context, scope string) error {
	var p Preview
	for start := 0; ; {
		page, err := j.HQ.Search(ctx, j.Token, scope, start, 100, "attachment")
		if err != nil {
			return err
		}
		p.Issues = page.Total
		for _, i := range page.Issues {
			var files []hqAttachment
			if err := decode(i.Fields["attachment"], &files); err != nil {
				return err
			}
			for _, f := range files {
				p.Attachments++
				p.AttachmentBytes += f.Size
			}
		}
		start += len(page.Issues)
		if len(page.Issues) == 0 || start >= page.Total {
			return j.save(ctx, Summary{Preview: &p})
		}
	}
}

// decode 解析欄位值；欄位不存在或為 null 時保留零值。
func decode(raw json.RawMessage, out any) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	return json.Unmarshal(raw, out)
}

// parseTime 解析總部時間（例如 2026-01-02T03:04:05.000+0800）。
func parseTime(s string) (time.Time, error) {
	for _, layout := range []string{"2006-01-02T15:04:05.000-0700", time.RFC3339Nano} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("無法解析時間 %q", s)
}

func cleanStrings(in []string) []string {
	out := []string{}
	for _, v := range in {
		if v = strings.TrimSpace(v); v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}
