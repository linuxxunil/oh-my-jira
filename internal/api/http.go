package api

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// apiError 回傳代碼與參數，訊息由前端依語言翻譯。
type apiError struct {
	Status int               `json:"-"`
	Code   string            `json:"code"`
	Params map[string]string `json:"params,omitempty"`
	Data   any               `json:"data,omitempty"`
}

func (e *apiError) Error() string { return e.Code }

func errCode(status int, code string, kv ...string) *apiError {
	e := &apiError{Status: status, Code: code}
	for i := 0; i+1 < len(kv); i += 2 {
		if e.Params == nil {
			e.Params = map[string]string{}
		}
		e.Params[kv[i]] = kv[i+1]
	}
	return e
}

var (
	errNotFound  = errCode(http.StatusNotFound, "not_found")
	errForbidden = errCode(http.StatusForbidden, "forbidden")
)

func badRequest(code string, kv ...string) *apiError {
	return errCode(http.StatusBadRequest, code, kv...)
}

type handler func(http.ResponseWriter, *http.Request) error

// h 把回傳錯誤的處理函式轉成 http.HandlerFunc。
func h(fn handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		err := fn(w, r)
		if err == nil {
			return
		}
		writeError(w, r, err)
	}
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var ae *apiError
	var pg *pgconn.PgError
	switch {
	case errors.As(err, &ae):
	case errors.Is(err, pgx.ErrNoRows):
		ae = errNotFound
	case errors.As(err, &pg) && pg.Code == "23505":
		ae = errCode(http.StatusConflict, "duplicate")
	case errors.As(err, &pg) && (pg.Code == "23503" || pg.Code == "23514"):
		ae = badRequest("invalid_reference")
	default:
		if mapped := mapDomainError(err); mapped != nil {
			ae = mapped
		} else {
			slog.Error("請求失敗", "method", r.Method, "path", r.URL.Path, "err", err)
			ae = errCode(http.StatusInternalServerError, "internal")
		}
	}
	writeJSON(w, ae.Status, ae)
}

func ok(w http.ResponseWriter, v any) error {
	writeJSON(w, http.StatusOK, v)
	return nil
}

func noContent(w http.ResponseWriter) error {
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// readJSON 讀取請求本文，未知欄位視為錯誤。
func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 4<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return badRequest("invalid_json")
	}
	return nil
}

func pathID(r *http.Request, name string) (int64, error) {
	id, err := strconv.ParseInt(chi.URLParam(r, name), 10, 64)
	if err != nil {
		return 0, errNotFound
	}
	return id, nil
}
