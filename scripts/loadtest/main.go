// loadtest 對一個「可拋棄」的環境灌入測試資料並模擬同時使用者。
//
//	go run ./scripts/loadtest -seed            # 灌資料（資料庫需是剛建立的 ohj_load*）
//	go run ./scripts/loadtest -duration 2m     # 量測
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

var (
	base     = flag.String("base", "http://127.0.0.1:18090", "API 位址")
	dsn      = flag.String("db", "postgres://postgres:test@localhost:55432/ohj_load?sslmode=disable", "資料庫")
	count    = flag.Int("issues", 200000, "issue 數")
	users    = flag.Int("users", 100, "同時使用者數")
	think    = flag.Duration("think", 3*time.Second, "平均思考時間，0 表示連續送出")
	duration = flag.Duration("duration", 2*time.Minute, "量測時間")
	seed     = flag.Bool("seed", false, "只灌資料")
)

const projects = 20

var words = []string{"登入", "付款", "報表", "匯出", "權限", "通知", "排程", "快取", "逾時", "版面", "附件", "搜尋", "同步", "帳號", "設定", "流程", "訂單", "庫存", "發票", "簽核",
	"API", "timeout", "crash", "login", "cache", "report", "export", "mobile", "database", "dashboard"}

func sentence(n int) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = words[rand.IntN(len(words))]
	}
	return strings.Join(parts, "")
}

func token(i int) string { return "loadtest-" + strconv.Itoa(i) }

func request(user int, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, *base+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("X-OHJ", "1")
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "ohj_session", Value: token(user)})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		return fmt.Errorf("%s %s: %d %.200s", method, path, res.StatusCode, raw)
	}
	if out != nil {
		var envelope struct{ Data json.RawMessage }
		if err := json.Unmarshal(raw, &envelope); err != nil {
			return err
		}
		if envelope.Data != nil {
			raw = envelope.Data
		}
		return json.Unmarshal(raw, out)
	}
	return nil
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func seedData(ctx context.Context, db *pgx.Conn) {
	var name string
	must(db.QueryRow(ctx, `SELECT current_database()`).Scan(&name))
	if !strings.HasPrefix(name, "ohj_load") {
		log.Fatalf("拒絕對 %s 灌資料（資料庫名稱需以 ohj_load 開頭）", name)
	}
	exec := func(sql string, args ...any) {
		start := time.Now()
		_, err := db.Exec(ctx, sql, args...)
		must(err)
		if d := time.Since(start); d > time.Second {
			log.Printf("%.60s… %s", sql, d.Round(time.Millisecond))
		}
	}
	// 虛擬使用者與其工作階段；第 0 位是管理員
	for i := 0; i <= *users; i++ {
		var id int64
		must(db.QueryRow(ctx, `INSERT INTO users (username, display_name, kind, is_admin) VALUES ($1,$2,'local',$3) RETURNING id`,
			fmt.Sprintf("load%d", i), fmt.Sprintf("測試員%d", i), i == 0).Scan(&id))
		sum := sha256.Sum256([]byte(token(i)))
		exec(`INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1,$2, now() + interval '7 days')`, sum[:], id)
	}
	for p := range projects {
		must(request(0, "POST", "/api/projects", map[string]any{"key": fmt.Sprintf("LD%c", 'A'+p), "name": fmt.Sprintf("負載專案 %d", p+1)}, nil))
	}
	// 一半使用者可看全部專案，另一半只看 10 個，讓權限過濾有作用
	exec(`INSERT INTO groups (name) VALUES ('load-all'), ('load-half')`)
	exec(`INSERT INTO group_members (group_id, user_id) SELECT g.id, u.id FROM users u JOIN groups g
		ON g.name = CASE WHEN substr(u.username::text, 5)::int % 2 = 0 THEN 'load-all' ELSE 'load-half' END WHERE u.username LIKE 'load%'`)
	exec(`INSERT INTO project_role_actors (project_id, role_id, group_id)
		SELECT p.id, (SELECT id FROM roles WHERE name='成員'), g.id FROM projects p CROSS JOIN groups g
		WHERE g.name='load-all' OR (g.name='load-half' AND right(p.key, 1) <= 'J')`)

	exec(`CREATE TEMP TABLE w AS SELECT $1::text[] AS w`, words)
	exec(`CREATE FUNCTION pg_temp.say(n int) RETURNS text LANGUAGE sql VOLATILE AS
		$$ SELECT string_agg(w[1 + floor(random()*cardinality(w))::int], '') FROM pg_temp.w, generate_series(1, n) $$`)
	exec(`INSERT INTO issues (project_id, type_id, key, summary, description, status_id, priority_id, assignee_id, reporter_id, creator_id, labels, created_at, updated_at)
		SELECT p.id, t.id, p.key || '-' || (g / $2 + 1), pg_temp.say(3 + g % 4), pg_temp.say(30 + g % 40), 1 + g % 3, 1 + g % 4,
			u.first + g % $3, u.first + (g * 7) % $3, u.first + (g * 7) % $3, ARRAY['l' || (g % 50)],
			now() - make_interval(mins => $1 - g) * 5, now() - make_interval(mins => $1 - g) * 5
		FROM generate_series(0, $1 - 1) g
		JOIN (SELECT id, key, row_number() OVER (ORDER BY id) - 1 AS n FROM projects) p ON p.n = g % $2
		JOIN LATERAL (SELECT id FROM issue_types WHERE project_id = p.id AND kind = 'standard' ORDER BY id OFFSET g % 3 LIMIT 1) t ON true
		CROSS JOIN (SELECT min(id) AS first FROM users WHERE username LIKE 'load%') u`, *count, projects, *users)
	exec(`INSERT INTO comments (issue_id, author_id, body) SELECT i.id, i.reporter_id, pg_temp.say(15 + (i.id % 20)::int) FROM issues i, generate_series(1, 2)`)
	exec(`ANALYZE`)

	wait := func() {
		for {
			var st struct {
				Issues, Documents, Pending int
				Rebuilding                 bool
			}
			must(request(0, "GET", "/api/admin/search", nil, &st))
			if st.Pending == 0 && !st.Rebuilding && st.Documents >= st.Issues {
				return
			}
			time.Sleep(2 * time.Second)
		}
	}
	wait()
	// 直接以 SQL 寫入的留言不會觸發索引，重建一次並量時間
	start := time.Now()
	must(request(0, "POST", "/api/admin/search/rebuild", nil, nil))
	wait()
	log.Printf("%d 筆重建索引完成，耗時 %s", *count, time.Since(start).Round(time.Second))
}

type stats struct {
	sync.Mutex
	times  map[string][]time.Duration
	errors map[string]int
	sample error
}

func (s *stats) add(name string, d time.Duration, err error) {
	s.Lock()
	defer s.Unlock()
	if err != nil {
		s.errors[name]++
		s.sample = err
		return
	}
	s.times[name] = append(s.times[name], d)
}

type found struct {
	Issues []struct {
		Key     string
		Summary string
	}
	Total int
}

func search(user int, jql string, out *found) error {
	return request(user, "POST", "/api/search", map[string]any{"jql": jql, "pageSize": 50}, out)
}

// key 回傳使用者可瀏覽的隨機 issue（前 10 個專案所有人都看得到）。
func key() string { return fmt.Sprintf("LD%c-%d", 'A'+rand.IntN(10), 1+rand.IntN(*count/projects)) }

func project() string { return fmt.Sprintf("LD%c", 'A'+rand.IntN(10)) }

type action struct {
	name   string
	weight int
	run    func(user int) error
}

var actions = []action{
	{"搜尋：專案＋狀態", 20, func(u int) error {
		return search(u, "project = "+project()+" AND status = 進行中 ORDER BY updated DESC", new(found))
	}},
	{"搜尋：中文子字串", 15, func(u int) error {
		return search(u, `text ~ "`+words[rand.IntN(20)]+words[rand.IntN(20)]+`" ORDER BY updated DESC`, new(found))
	}},
	{"搜尋：指派給我的未解決", 15, func(u int) error {
		return search(u, "assignee = currentUser() AND resolution = Unresolved", new(found))
	}},
	{"搜尋：全部、依優先序", 5, func(u int) error { return search(u, "ORDER BY priority DESC, updated DESC", new(found)) }},
	{"開啟 issue", 30, func(u int) error { return request(u, "GET", "/api/issues/"+key(), nil, nil) }},
	{"建立 issue", 5, func(u int) error {
		var cfg struct {
			Types []struct {
				ID   int64
				Name string
			}
		}
		p := project()
		if err := request(u, "GET", "/api/projects/"+p+"/config", nil, &cfg); err != nil {
			return err
		}
		i := slices.IndexFunc(cfg.Types, func(t struct {
			ID   int64
			Name string
		}) bool {
			return t.Name == "Task"
		})
		return request(u, "POST", "/api/issues", map[string]any{"projectKey": p, "typeId": cfg.Types[i].ID, "fields": map[string]any{"summary": sentence(5)}}, nil)
	}},
	{"編輯 issue", 10, func(u int) error {
		return request(u, "PATCH", "/api/issues/"+key(), map[string]any{"changes": map[string]any{"description": sentence(30)}}, nil)
	}},
}

func pick() action {
	total := 0
	for _, a := range actions {
		total += a.weight
	}
	n := rand.IntN(total)
	for _, a := range actions {
		if n -= a.weight; n < 0 {
			return a
		}
	}
	return actions[0]
}

// freshness 量測儲存後多久可搜尋到。
func freshness(ctx context.Context, s *stats) {
	for ctx.Err() == nil {
		k, mark := key(), "新鮮度"+strconv.Itoa(rand.IntN(1<<30))
		must(request(0, "PATCH", "/api/issues/"+k, map[string]any{"changes": map[string]any{"summary": mark}}, nil))
		start := time.Now()
		for {
			var r found
			err := search(0, `summary ~ "`+mark+`"`, &r)
			if err == nil && r.Total > 0 {
				s.add("儲存後可搜尋到", time.Since(start), nil)
				break
			}
			if time.Since(start) > 30*time.Second {
				s.add("儲存後可搜尋到", 0, fmt.Errorf("30 秒仍搜不到 %s: %v", k, err))
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		time.Sleep(2 * time.Second)
	}
}

func main() {
	flag.Parse()
	ctx := context.Background()
	if *seed {
		db, err := pgx.Connect(ctx, *dsn)
		must(err)
		defer db.Close(ctx)
		seedData(ctx, db)
		return
	}
	http.DefaultTransport.(*http.Transport).MaxIdleConnsPerHost = *users
	s := &stats{times: map[string][]time.Duration{}, errors: map[string]int{}}
	run, cancel := context.WithTimeout(ctx, *duration)
	defer cancel()
	var wg sync.WaitGroup
	wg.Go(func() { freshness(run, s) })
	for u := 1; u <= *users; u++ {
		wg.Go(func() {
			for run.Err() == nil {
				if *think > 0 {
					select {
					case <-run.Done():
						return
					case <-time.After(time.Duration(rand.Int64N(int64(2 * *think)))):
					}
				}
				a := pick()
				start := time.Now()
				err := a.run(u)
				s.add(a.name, time.Since(start), err)
			}
		})
	}
	wg.Wait()

	names := make([]string, 0, len(s.times))
	total := 0
	for n, l := range s.times {
		names = append(names, n)
		total += len(l)
	}
	slices.Sort(names)
	fmt.Printf("使用者 %d、平均思考 %s、歷時 %s，%.1f 請求／秒\n\n", *users, *think, *duration, float64(total)/duration.Seconds())
	fmt.Println("| 操作 | 次數 | p50 | p95 | p99 | 最大 | 錯誤 |")
	fmt.Println("|---|---:|---:|---:|---:|---:|---:|")
	ms := func(d time.Duration) string { return d.Round(time.Millisecond).String() }
	for _, n := range names {
		l := s.times[n]
		slices.Sort(l)
		at := func(q float64) string { return ms(l[int(q*float64(len(l)-1))]) }
		fmt.Printf("| %s | %d | %s | %s | %s | %s | %d |\n", n, len(l), at(.5), at(.95), at(.99), ms(l[len(l)-1]), s.errors[n])
	}
	if s.sample != nil {
		fmt.Println("\n錯誤範例：", s.sample, s.errors)
	}
}
