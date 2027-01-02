package structure

import (
	"context"
	"encoding/json"

	"github.com/linuxxunil/oh-my-jira/internal/issue"
)

type MoveInput struct {
	RowID    string `json:"rowId"`
	TargetID string `json:"targetId"` // 空字串表示移到最上層最後
	Zone     string `json:"zone"`     // before、after、inside
}

var relationField = map[string]string{"subtask": "parentId", "epic": "epicId", "parentLink": "parentLinkId"}

// Move 依畫面上的拖放移動一列。手動節點只改排列；由 extend 產生的列改的是原生關係。
func (s *Service) Move(ctx context.Context, a issue.Actor, id int64, in MoveInput) error {
	if _, err := s.Get(ctx, s.Pool, a, id, Edit); err != nil {
		return err
	}
	forest, err := s.Forest(ctx, a, id)
	if err != nil {
		return err
	}
	rows := map[string]*Row{}
	for _, r := range forest.Rows {
		rows[r.ID] = r
	}
	src := rows[in.RowID]
	if src == nil {
		return &Error{"structure_stale"}
	}
	var target *Row
	if in.TargetID != "" {
		if target = rows[in.TargetID]; target == nil {
			return &Error{"structure_stale"}
		}
		for r := target; r != nil; r = rows[r.ParentID] {
			if r == src {
				return &Error{"hierarchy_cycle"}
			}
		}
	}
	// 新的父列
	var parent *Row
	if target != nil {
		if in.Zone == "inside" {
			parent = target
		} else if in.Zone == "before" || in.Zone == "after" {
			parent = rows[target.ParentID]
		} else {
			return &Error{"invalid_value"}
		}
	}

	if src.NodeID != nil {
		var parentNode, after *int64
		if parent != nil {
			if parent.NodeID == nil {
				return &Error{"structure_target_generated"}
			}
			parentNode = parent.NodeID
		}
		toEnd := target == nil || in.Zone == "inside"
		if !toEnd {
			if target.NodeID == nil {
				return &Error{"structure_target_generated"}
			}
			if in.Zone == "after" {
				after = target.NodeID
			} else {
				// before：放在目標前一個同層節點之後
				for _, r := range forest.Rows {
					if r == target {
						break
					}
					if r.ParentID == target.ParentID && r.NodeID != nil && r != src {
						after = r.NodeID
					}
				}
			}
		}
		return s.MoveNode(ctx, a, id, *src.NodeID, parentNode, after, toEnd)
	}

	if src.Kind != "issue" || src.Relation == "" || src.Relation == "insert" {
		return &Error{"structure_move_generated"}
	}
	old := rows[src.ParentID]
	if parent == old {
		return &Error{"structure_move_generated"} // 產生的列順序由產生器決定
	}
	if parent == nil || parent.Issue == nil || old == nil || old.Issue == nil {
		return &Error{"structure_move_generated"}
	}
	if linkType := linkTypeID(src.Relation); linkType != 0 {
		if cycle, err := s.linkReaches(ctx, linkType, src.Issue.ID, parent.Issue.ID); err != nil {
			return err
		} else if cycle {
			return &Error{"hierarchy_cycle"}
		}
		// 移除舊連結的權限先確認，避免只加了新連結
		if !old.Issue.CanEdit {
			return ErrForbidden
		}
		var linkID int64
		if err := s.Pool.QueryRow(ctx, `SELECT id FROM issue_links WHERE type_id=$1 AND source_id=$2 AND target_id=$3 AND deleted_at IS NULL`,
			linkType, old.Issue.ID, src.Issue.ID).Scan(&linkID); err != nil {
			return &Error{"structure_stale"}
		}
		// 先加新連結再移除舊連結，失敗時不會遺失關係
		if err := s.Issues.AddLink(ctx, a, parent.Issue.ID, linkType, src.Issue.Key, true); err != nil {
			return err
		}
		return s.Issues.Delete(ctx, a, old.Issue.ID, "link", linkID)
	}
	field := relationField[src.Relation]
	before, err := json.Marshal(old.Issue.ID)
	if err != nil {
		return err
	}
	after, err := json.Marshal(parent.Issue.ID)
	if err != nil {
		return err
	}
	_, err = s.Issues.Update(ctx, a, src.Issue.ID, issue.UpdateInput{
		Changes:  map[string]json.RawMessage{field: after},
		Original: map[string]json.RawMessage{field: before},
	})
	return err
}

// linkReaches 回傳沿同類型連結由 from 是否可到達 to（會形成循環）。
func (s *Service) linkReaches(ctx context.Context, linkType, from, to int64) (bool, error) {
	var found bool
	err := s.Pool.QueryRow(ctx, `WITH RECURSIVE down(id) AS (
		SELECT $2::bigint
		UNION
		SELECT l.target_id FROM down JOIN issue_links l ON l.source_id = down.id AND l.type_id = $1 AND l.deleted_at IS NULL
	) SELECT EXISTS(SELECT 1 FROM down WHERE id = $3)`, linkType, from, to).Scan(&found)
	return found, err
}
