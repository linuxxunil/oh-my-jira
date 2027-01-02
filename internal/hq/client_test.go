package hq_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/linuxxunil/oh-my-jira/internal/hq"
)

func client(url string) *hq.Client {
	c := hq.New(url, 1, 0)
	c.Backoff = time.Millisecond
	return c
}

func TestRetryOnThrottle(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("發出 %s 請求", r.Method)
		}
		switch calls.Add(1) {
		case 1:
			w.WriteHeader(http.StatusTooManyRequests)
		case 2:
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			_, _ = io.WriteString(w, `{"name":"amy"}`)
		}
	}))
	defer s.Close()
	name, err := client(s.URL).Myself(context.Background(), "t")
	if err != nil || name != "amy" || calls.Load() != 3 {
		t.Fatal(name, err, calls.Load())
	}
}

func TestNoRetryAndNoRedirect(t *testing.T) {
	var calls atomic.Int32
	var leaked atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { leaked.Store(true) }))
	defer other.Close()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/rest/api/2/myself" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		http.Redirect(w, r, other.URL, http.StatusFound)
	}))
	defer s.Close()
	c := client(s.URL)
	if _, err := c.Myself(context.Background(), "t"); !errors.Is(err, hq.ErrUnauthorized) || calls.Load() != 1 {
		t.Fatal(err, calls.Load())
	}
	if _, err := c.Fields(context.Background(), "t"); err == nil {
		t.Fatal("轉址應視為失敗")
	}
	if err := c.Download(context.Background(), "t", other.URL+"/a", func(io.Reader) error { return nil }); err == nil || leaked.Load() {
		t.Fatal("權杖不可送到其他主機", err)
	}
}
