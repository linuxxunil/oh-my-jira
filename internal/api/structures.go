package api

import (
	"encoding/json"
	"net/http"

	"github.com/linuxxunil/oh-my-jira/internal/structure"
)

// structureRoute 解析 structure ID。
func (s *server) structureRoute(fn func(w http.ResponseWriter, r *http.Request, id int64) error) handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r, "id")
		if err != nil {
			return err
		}
		if s.Structures == nil {
			return errNotFound
		}
		return fn(w, r, id)
	}
}

func (s *server) listStructures(w http.ResponseWriter, r *http.Request) error {
	items, err := s.Structures.List(r.Context(), actor(r))
	if err != nil {
		return err
	}
	return ok(w, items)
}

func (s *server) saveStructure(w http.ResponseWriter, r *http.Request) error {
	var in structure.SaveInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	var id int64
	if r.Method == http.MethodPut {
		var err error
		if id, err = pathID(r, "id"); err != nil {
			return err
		}
	}
	id, err := s.Structures.Save(r.Context(), actor(r), id, in)
	if err != nil {
		return err
	}
	return ok(w, map[string]int64{"id": id})
}

func (s *server) getStructure(w http.ResponseWriter, r *http.Request, id int64) error {
	st, err := s.Structures.Get(r.Context(), s.Pool, actor(r), id, structure.View)
	if err != nil {
		return err
	}
	forest, err := s.Structures.Forest(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	return ok(w, map[string]any{"structure": st, "forest": forest})
}

func (s *server) deleteStructure(w http.ResponseWriter, r *http.Request, id int64) error {
	return done(w, s.Structures.Remove(r.Context(), actor(r), id))
}

func (s *server) addNode(w http.ResponseWriter, r *http.Request, id int64) error {
	var in structure.AddInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	node, err := s.Structures.Add(r.Context(), actor(r), id, in)
	if err != nil {
		return err
	}
	return ok(w, map[string]int64{"id": node})
}

func (s *server) editNode(w http.ResponseWriter, r *http.Request, id int64) error {
	node, err := pathID(r, "nodeId")
	if err != nil {
		return err
	}
	var in struct {
		Title  string
		Config structure.Config
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	return done(w, s.Structures.Edit(r.Context(), actor(r), id, node, in.Title, in.Config))
}

func (s *server) removeNode(w http.ResponseWriter, r *http.Request, id int64) error {
	node, err := pathID(r, "nodeId")
	if err != nil {
		return err
	}
	return done(w, s.Structures.RemoveNode(r.Context(), actor(r), id, node))
}

func (s *server) moveRow(w http.ResponseWriter, r *http.Request, id int64) error {
	var in structure.MoveInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	return done(w, s.Structures.Move(r.Context(), actor(r), id, in))
}

func (s *server) structureHistory(w http.ResponseWriter, r *http.Request, id int64) error {
	list, err := s.Structures.History(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	return ok(w, list)
}

func (s *server) undoStructure(w http.ResponseWriter, r *http.Request, id int64) error {
	return done(w, s.Structures.Undo(r.Context(), actor(r), id))
}

type viewDTO struct {
	ID      int64           `json:"id"`
	OwnerID int64           `json:"ownerId"`
	Name    string          `json:"name"`
	Columns json.RawMessage `json:"columns"`
	Shared  bool            `json:"shared"`
}

func (s *server) listViews(w http.ResponseWriter, r *http.Request) error {
	items, err := list[viewDTO](s, r, `SELECT id, owner_id, name, columns, shared FROM structure_views WHERE owner_id=$1 OR shared ORDER BY name, id`, currentUser(r).ID)
	if err != nil {
		return err
	}
	return ok(w, items)
}

// saveView 以名稱覆寫自己的欄位檢視。
func (s *server) saveView(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name    string
		Columns []map[string]string
		Shared  bool
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if in.Name == "" || len(in.Columns) == 0 || len(in.Columns) > 40 {
		return badRequest("required", "field", "name")
	}
	_, err := s.Pool.Exec(r.Context(), `INSERT INTO structure_views (owner_id, name, columns, shared) VALUES ($1,$2,$3,$4)
		ON CONFLICT (owner_id, name) DO UPDATE SET columns=EXCLUDED.columns, shared=EXCLUDED.shared`, currentUser(r).ID, in.Name, in.Columns, in.Shared)
	return done(w, err)
}

func (s *server) deleteView(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	_, err = s.Pool.Exec(r.Context(), `DELETE FROM structure_views WHERE id=$1 AND owner_id=$2`, id, currentUser(r).ID)
	return done(w, err)
}

// pickIssues 供父層選擇器使用：以編號或摘要找可瀏覽的 issue（不依賴搜尋服務）。
func (s *server) pickIssues(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query().Get("q")
	ids, admin := currentPerms(r).Projects("browse")
	items, err := list[struct {
		ID      int64  `json:"id"`
		Key     string `json:"key"`
		Summary string `json:"summary"`
	}](s, r, `SELECT i.id, i.key, CASE WHEN i.restricted THEN '' ELSE i.summary END FROM issues i JOIN issue_types t ON t.id=i.type_id
		WHERE ($1 = '' OR i.key = upper($1) OR i.summary ILIKE '%' || replace(replace(replace($1,'\','\\'),'%','\%'),'_','\_') || '%')
		AND ($2 = '' OR t.kind = $2) AND ($4 OR i.project_id = ANY($3)) AND NOT i.voided
		ORDER BY (i.key = upper($1)) DESC, i.updated_at DESC LIMIT 20`, q, r.URL.Query().Get("kind"), ids, admin)
	if err != nil {
		return err
	}
	return ok(w, items)
}
