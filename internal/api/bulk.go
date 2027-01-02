package api

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/linuxxunil/oh-my-jira/internal/issue"
)

const (
	maxBulk   = 500
	maxExport = 10000
)

type bulkFailure struct {
	Key    string            `json:"key"`
	Code   string            `json:"code"`
	Params map[string]string `json:"params,omitempty"`
}

// bulkChange 逐張套用編輯或轉換；每張獨立，失敗者附原因，不影響其他張。
func (s *server) bulkChange(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Keys []string
		// Changes 是欄位編輯；AddLabels 附加標籤而不覆蓋。
		Changes   map[string]json.RawMessage
		AddLabels []string
		// ToStatus 非零表示轉換到該狀態，Fields 為轉換畫面欄位。
		ToStatus int64
		Fields   map[string]json.RawMessage
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if len(in.Keys) == 0 || len(in.Keys) > maxBulk {
		return badRequest("invalid_value", "field", "keys")
	}
	if len(in.Changes) == 0 && len(in.AddLabels) == 0 && in.ToStatus == 0 {
		return badRequest("required", "field", "changes")
	}
	ctx, a := r.Context(), actor(r)
	succeeded, failed := []string{}, []bulkFailure{}
	apply := func(key string) error {
		i, err := s.Issues.Get(ctx, a, key)
		if err != nil {
			return err
		}
		if in.ToStatus != 0 {
			transitions, err := s.Issues.Transitions(ctx, a, i)
			if err != nil {
				return err
			}
			for _, t := range transitions {
				if t.To == in.ToStatus {
					_, err := s.Issues.Transition(ctx, a, i.ID, issue.TransitionInput{TransitionID: t.ID, Fields: in.Fields})
					return err
				}
			}
			return issue.ErrTransitionUnavailable
		}
		changes := map[string]json.RawMessage{}
		for k, v := range in.Changes {
			changes[k] = v
		}
		if len(in.AddLabels) > 0 {
			labels := slices.Clone(i.Labels)
			for _, l := range in.AddLabels {
				if !slices.Contains(labels, l) {
					labels = append(labels, l)
				}
			}
			raw, err := json.Marshal(labels)
			if err != nil {
				return err
			}
			changes["labels"] = raw
		}
		_, err = s.Issues.Update(ctx, a, i.ID, issue.UpdateInput{Changes: changes})
		return err
	}
	for _, key := range in.Keys {
		if err := apply(key); err != nil {
			mapped := mapDomainError(err)
			if mapped == nil {
				var known *apiError
				if !errors.As(err, &known) {
					return err
				}
				mapped = known
			}
			failed = append(failed, bulkFailure{key, mapped.Code, mapped.Params})
			continue
		}
		succeeded = append(succeeded, key)
	}
	return ok(w, map[string]any{"succeeded": succeeded, "failed": failed})
}

// safeCell 避免試算表把使用者內容當公式執行。
func safeCell(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r\n＝＋－＠", []rune(v)[0]) {
		return "'" + v
	}
	return v
}

// exportCSV 匯出目前查詢的結果（依使用者權限，最多 10,000 筆）。
func (s *server) exportCSV(w http.ResponseWriter, r *http.Request) error {
	if s.Search == nil {
		return errCode(http.StatusServiceUnavailable, "search_unavailable")
	}
	ctx := r.Context()
	var ids []int64
	cursor := ""
	for {
		page, err := s.Search.Search(ctx, actor(r), r.URL.Query().Get("jql"), cursor, 1000)
		if err != nil {
			return err
		}
		ids = append(ids, page.IDs...)
		if cursor = page.Next; cursor == "" || len(ids) >= maxExport {
			break
		}
	}
	truncated := cursor != ""
	issues, err := issue.ByIDs(ctx, s.Pool, ids)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="issues-%s.csv"`, time.Now().Format("20060102-150405")))
	if truncated {
		w.Header().Set("X-Truncated", "true")
	}
	_, _ = w.Write([]byte("\uFEFF")) // 讓 Excel 以 UTF-8 開啟
	out := csv.NewWriter(w)
	_ = out.Write([]string{"Key", "Type", "Summary", "Status", "Priority", "Assignee", "Reporter", "Resolution", "Labels", "Due", "Original Estimate (h)", "Remaining Estimate (h)", "Created", "Updated", "Description"})
	text := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	hours := func(p *int) string {
		if p == nil {
			return ""
		}
		return fmt.Sprintf("%.2f", float64(*p)/3600)
	}
	for _, i := range issues {
		if i.Restricted {
			i.Summary, i.Description, i.AssigneeName, i.Labels = "", "", nil, nil
		}
		row := []string{i.Key, i.TypeName, i.Summary, i.StatusName, text(i.PriorityName), text(i.AssigneeName), text(i.ReporterName), text(i.ResolutionName),
			strings.Join(i.Labels, " "), text(i.Duedate), hours(i.OriginalEstimate), hours(i.RemainingEstimate),
			i.CreatedAt.Format(time.RFC3339), i.UpdatedAt.Format(time.RFC3339), i.Description}
		for n := range row {
			row[n] = safeCell(row[n])
		}
		if err := out.Write(row); err != nil {
			return nil // 用戶端中斷
		}
	}
	out.Flush()
	return nil
}
