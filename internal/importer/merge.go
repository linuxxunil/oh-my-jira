package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type querier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

// mergeHQ 把總部的值寫進一列中繼資料，但保留本地在上次匯入後改過的欄位。
// table 與 values 的鍵只能來自程式內的常數。回傳是否有欄位因此保留本地值。
func mergeHQ(ctx context.Context, db querier, table string, id int64, values map[string]any) (bool, error) {
	incoming, err := json.Marshal(values)
	if err != nil {
		return false, err
	}
	// 經 jsonb_populate_record 轉成欄位型別後再比較，時間與日期的寫法才一致
	var current, next, base map[string]json.RawMessage
	err = db.QueryRow(ctx, fmt.Sprintf(`SELECT to_jsonb(t), to_jsonb(jsonb_populate_record(t, $2::jsonb)),
			(SELECT to_jsonb(jsonb_populate_record(t, b.base)) FROM hq_meta_base b WHERE b.kind=$3 AND b.local_id=t.id)
		FROM %s t WHERE t.id=$1`, table), id, string(incoming), table).Scan(&current, &next, &base)
	if err != nil {
		return false, err
	}
	columns := slices.Sorted(maps.Keys(values))
	apply := columns[:0:0]
	kept := false
	seen := map[string]json.RawMessage{}
	for _, c := range columns {
		seen[c] = next[c]
		if base == nil || string(current[c]) == string(base[c]) {
			apply = append(apply, c)
		} else {
			kept = true
		}
	}
	if len(apply) > 0 {
		list := strings.Join(apply, ", ")
		if _, err := db.Exec(ctx, fmt.Sprintf(`UPDATE %s SET (%s) = (SELECT %s FROM jsonb_populate_record(%s, $2::jsonb)) WHERE id=$1`,
			table, list+", id", list+", id", table), id, string(incoming)); err != nil {
			return false, errors.Join(errors.New("合併 "+table), err)
		}
	}
	stored, err := json.Marshal(seen)
	if err != nil {
		return false, err
	}
	_, err = db.Exec(ctx, `INSERT INTO hq_meta_base (kind, local_id, base) VALUES ($1,$2,$3::jsonb)
		ON CONFLICT (kind, local_id) DO UPDATE SET base=$3::jsonb`, table, id, string(stored))
	return kept, err
}
