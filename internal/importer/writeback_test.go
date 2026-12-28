package importer_test

import (
	"context"
	"strings"
	"testing"

	"github.com/linuxxunil/oh-my-jira/internal/hq"
	"github.com/linuxxunil/oh-my-jira/internal/importer"
)

func (e *env) exec(sql string, args ...any) {
	e.t.Helper()
	if _, err := e.pool.Exec(context.Background(), sql, args...); err != nil {
		e.t.Fatal(sql, err)
	}
}

// edit 模擬使用者在本地修改。
func (e *env) edit(key, set string) {
	e.t.Helper()
	e.exec(`UPDATE issues SET `+set+` WHERE key=$1`, key)
	e.exec(`INSERT INTO changes (issue_id, actor_id, source, items) SELECT id,$2,'user','[]' FROM issues WHERE key=$1`, key, e.admin)
}

func (e *env) push(mode string) (importer.Run, string) {
	e.t.Helper()
	run := e.run(mode)
	items, err := e.s.Items(context.Background(), run.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	var out []string
	for _, i := range items {
		out = append(out, i.Kind+" "+i.Key+" "+i.Outcome+" "+i.Reason)
	}
	out = append(out, "run "+run.Status+" "+run.Error)
	return run, strings.Join(out, "\n")
}

func contains(t *testing.T, items string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(items, w) {
			t.Errorf("缺少 %q\n%s", w, items)
		}
	}
}

func writeSetup(t *testing.T) *env {
	e := setup(t)
	e.run("import")
	e.hq.Writable = true
	writer, err := hq.NewWriter(e.s.HQ, "uat", true)
	if err != nil {
		t.Fatal(err)
	}
	e.s.Writer, e.s.Env = writer, "uat"
	e.exec(`UPDATE projects SET writeback=true, writeback_notify='accept', writeback_env='uat' WHERE key='ABC'`)
	return e
}

func TestWriterGuards(t *testing.T) {
	c := hq.New("http://example.test", 1, 0)
	for _, x := range []struct {
		env     string
		enabled bool
	}{{"dev", true}, {"", true}, {"uat", false}, {"prod", false}} {
		if w, err := hq.NewWriter(c, x.env, x.enabled); err == nil || w != nil {
			t.Error("應拒絕", x)
		}
	}
}

func TestWriteback(t *testing.T) {
	e := writeSetup(t)
	e.hq.Lock()
	story := e.hq.Issues["ABC-2"]
	story.Fields["environment"] = "總部端改的"
	story.Fields["description"] = "總部版描述"
	e.hq.Unlock()
	e.edit("ABC-2", `summary='本地標題', description='本地版描述', labels='{api,new}'`)
	e.exec(`INSERT INTO comments (issue_id, author_id, body) SELECT id,$1,'本地留言' FROM issues WHERE key='ABC-2'`, e.admin)

	_, planned := e.push("push_preview")
	contains(t, planned, "update ABC-2 planned summary", "update ABC-2 planned labels", "update ABC-2 skipped remote_changed:environment", "update ABC-2 conflict description", "comment ABC-2 planned")
	if w := e.hq.Writes(); len(w) != 0 {
		t.Fatal("預覽不得寫入", w)
	}

	_, done := e.push("push")
	contains(t, done, "update ABC-2 done summary", "update ABC-2 conflict description", "comment ABC-2 done")
	e.hq.Lock()
	if story.Fields["summary"] != "本地標題" || story.Fields["description"] != "總部版描述" || story.Fields["environment"] != "總部端改的" {
		t.Fatal(story.Fields)
	}
	last := story.Comments[len(story.Comments)-1]["body"].(string)
	restricted := story.Comments[3]["body"]
	n := len(story.Comments)
	e.hq.Unlock()
	if !strings.HasPrefix(last, "[oh-my-jira R，") || !strings.HasSuffix(last, "本地留言") || restricted != "機密留言" || n != 5 {
		t.Fatal(last, restricted, n)
	}
	// 本地內容不被總部版本改動
	e.expect(`SELECT description||'|'||environment FROM issues WHERE key='ABC-2'`, "本地版描述|")

	// 重跑：不重複留言、不再寫已同步欄位，衝突仍在
	writes := len(e.hq.Writes())
	_, again := e.push("push")
	contains(t, again, "update ABC-2 conflict description")
	if got := e.hq.Writes(); len(got) != writes {
		t.Fatal(got[writes:])
	}
}

func TestWritebackStatusAndRejectedField(t *testing.T) {
	e := writeSetup(t)
	review, closed, open := status("20", "In Review", "indeterminate"), status("30", "Closed", "done"), status("10", "Open", "new")
	e.hq.Lock()
	e.hq.Transitions = map[string][]M{"10": {{"id": "1", "name": "送審", "to": review}}, "20": {{"id": "2", "name": "結案", "to": closed, "fields": M{"resolution": M{}}}}}
	e.hq.ReadOnlyFields = map[string]bool{"labels": true}
	e.hq.Issues["ABC-1"].Fields["status"] = open
	e.hq.Unlock()
	e.exec(`INSERT INTO statuses (hq_id, name, category) VALUES ('30','Closed','done') ON CONFLICT DO NOTHING`)
	// 本地 workflow 提供多步路徑
	e.exec(`UPDATE workflows SET definition=jsonb_build_object('statuses', (SELECT jsonb_agg(id) FROM statuses WHERE hq_id IN ('10','20','30')),
		'initial', (SELECT id FROM statuses WHERE hq_id='10'), 'transitions', jsonb_build_array(
		jsonb_build_object('id','a','name','a','from', jsonb_build_array((SELECT id FROM statuses WHERE hq_id='10')), 'to', (SELECT id FROM statuses WHERE hq_id='20')),
		jsonb_build_object('id','b','name','b','from', jsonb_build_array((SELECT id FROM statuses WHERE hq_id='20')), 'to', (SELECT id FROM statuses WHERE hq_id='30'))))`)
	e.edit("ABC-1", `summary='新', labels='{x}', status_id=(SELECT id FROM statuses WHERE hq_id='30'), resolution_id=(SELECT id FROM resolutions WHERE hq_id='1')`)
	_, done := e.push("push")
	contains(t, done, "update ABC-1 done summary", "update ABC-1 failed labels", "status ABC-1 done")
	e.hq.Lock()
	defer e.hq.Unlock()
	got := e.hq.Issues["ABC-1"].Fields
	if got["status"].(M)["id"] != "30" || got["summary"] != "新" || got["resolution"] == nil {
		t.Fatal(got)
	}
}

func TestWritebackCreate(t *testing.T) {
	e := writeSetup(t)
	create := func(key string) {
		e.exec(`INSERT INTO issues (project_id, type_id, key, summary, status_id, reporter_id, creator_id)
			SELECT i.project_id, i.type_id, $1, '本地新增', (SELECT id FROM statuses WHERE hq_id='10'), $2, $2 FROM issues i WHERE i.key='ABC-2'`, key, e.admin)
		e.exec(`INSERT INTO changes (issue_id, actor_id, source, items) SELECT id,$2,'user','[]' FROM issues WHERE key=$1`, key, e.admin)
	}
	posts := func() (n int) {
		for _, w := range e.hq.Writes() {
			if w == "POST /rest/api/2/issue" {
				n++
			}
		}
		return n
	}

	// 總部已建立但回應遺失：以標記認領，不重送
	create("ABC-L1")
	e.hq.Lose = map[string]bool{"POST /rest/api/2/issue": true}
	_, items := e.push("push")
	contains(t, items, "create ABC-101 done ABC-L1")
	if posts() != 1 {
		t.Fatal(posts())
	}
	e.expect(`SELECT i.key FROM issue_aliases a JOIN issues i ON i.id=a.issue_id WHERE a.alias='ABC-L1'`, "ABC-101")

	// 回應遺失且搜尋不到：停在待人工確認，之後也不重送
	create("ABC-L2")
	e.hq.Fail["/rest/api/2/issue"] = 500
	for range 2 {
		_, items = e.push("push")
		contains(t, items, "create ABC-L2 conflict create_unconfirmed")
	}
	if posts() != 2 {
		t.Fatal("不應重送", posts())
	}
	e.expect(`SELECT count(*) FROM hq_creates`, "1")

	// 重跑沒有新的寫入
	writes := len(e.hq.Writes())
	e.push("push")
	if len(e.hq.Writes()) != writes {
		t.Fatal(e.hq.Writes()[writes:])
	}
}

func TestWritebackGates(t *testing.T) {
	e := writeSetup(t)
	e.edit("ABC-2", `summary='改'`)

	// 正式環境只做登記為實測過的操作
	e.s.Env = "prod"
	e.exec(`UPDATE projects SET writeback_env='prod'`)
	_, items := e.push("push")
	contains(t, items, "update ABC-2 skipped op_unverified")

	// 專案未開啟
	e.s.Env = "uat"
	e.exec(`UPDATE projects SET writeback=false, writeback_env='uat'`)
	_, items = e.push("push")
	contains(t, items, "project ABC skipped project_writeback_off")

	// 暫停
	e.exec(`UPDATE projects SET writeback=true`)
	e.exec(`UPDATE hq_writeback SET paused=true`)
	if run, _ := e.push("push"); run.Status != "failed" || run.Error != "writeback_paused" {
		t.Fatal(run.Status, run.Error)
	}

	// 沒有 Writer（開發環境）
	e.exec(`UPDATE hq_writeback SET paused=false`)
	e.s.Writer = nil
	if run, _ := e.push("push"); run.Status != "failed" || run.Error != "writeback_off" {
		t.Fatal(run.Status, run.Error)
	}
	if w := e.hq.Writes(); len(w) != 0 {
		t.Fatal(w)
	}
}

func TestWritebackAfterRestoreAndCopy(t *testing.T) {
	e := writeSetup(t)
	e.edit("ABC-2", `summary='  故事  '`) // 只差前後空白
	_, items := e.push("push")
	if w := e.hq.Writes(); len(w) != 0 {
		t.Fatal("空白差異不應寫入", w, items)
	}

	// 正式資料複製到另一個環境：開關不沿用
	e.edit("ABC-2", `summary='改'`)
	e.exec(`UPDATE projects SET writeback_env='prod'`)
	_, items = e.push("push")
	contains(t, items, "project ABC skipped project_writeback_off")

	// 備份還原後的暫停標記
	e.exec(`UPDATE projects SET writeback_env='uat'`)
	e.exec(`INSERT INTO app_state (key, value) VALUES ('writeback_hold', 'restored')`)
	if run, _ := e.push("push"); run.Status != "failed" || run.Error != "writeback_paused" {
		t.Fatal(run.Status, run.Error)
	}
	if w := e.hq.Writes(); len(w) != 0 {
		t.Fatal(w)
	}
}

func TestWritebackCreateAfterRestoreDoesNotDuplicate(t *testing.T) {
	e := writeSetup(t)
	e.exec(`INSERT INTO issues (project_id, type_id, key, summary, status_id, reporter_id, creator_id)
		SELECT i.project_id, i.type_id, 'ABC-L1', '本地新增', (SELECT id FROM statuses WHERE hq_id='10'), $1, $1 FROM issues i WHERE i.key='ABC-2'`, e.admin)
	id := e.query(`SELECT id FROM issues WHERE key='ABC-L1'`)
	e.push("push")
	e.expect(`SELECT key FROM issues WHERE id=`+id, "ABC-101")
	// 模擬還原到建立之前的備份
	e.exec(`DELETE FROM hq_base WHERE issue_id=` + id)
	e.exec(`DELETE FROM issue_aliases WHERE issue_id=` + id)
	e.exec(`UPDATE issues SET key='ABC-L1', hq_key=NULL, hq_id=NULL WHERE id=` + id)
	writes := len(e.hq.Writes())
	e.push("push")
	e.expect(`SELECT key FROM issues WHERE id=`+id, "ABC-101")
	for _, w := range e.hq.Writes()[writes:] {
		if w == "POST /rest/api/2/issue" {
			t.Fatal("重複建立")
		}
	}
}

func TestImportLeavesUnconfirmedCreateAlone(t *testing.T) {
	e := writeSetup(t)
	e.exec(`INSERT INTO hq_creates (issue_id, marker) SELECT id, 'ohj-pending' FROM issues WHERE key='ABC-2'`)
	e.hq.Lock()
	e.hq.Issues["ABC-9"] = newIssue("109", "ABC-9", "Story", "剛建立的", M{"labels": []string{"ohj-pending"}})
	e.hq.Unlock()
	e.run("import")
	e.expect(`SELECT count(*) FROM issues WHERE hq_key='ABC-9'`, "0")
}
