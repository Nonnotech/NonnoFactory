package items

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func call(s *Server, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	return rec
}

func errorOf(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var e struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil {
		t.Fatalf("body %q is not a JSON error: %v", rec.Body, err)
	}
	return e.Error
}

func TestHiddenDeleteExisting(t *testing.T) {
	s := NewServer()
	call(s, "POST", "/items", `{"name":"a"}`)
	call(s, "POST", "/items", `{"name":"b"}`)
	rec := call(s, "DELETE", "/items/1", "")
	if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
		t.Fatalf("delete: %d %q", rec.Code, rec.Body)
	}
	var list []Item
	rec = call(s, "GET", "/items", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list) != 1 || list[0].ID != 2 {
		t.Fatalf("list after delete: %s", rec.Body)
	}
}

func TestHiddenDeleteMissing(t *testing.T) {
	s := NewServer()
	call(s, "POST", "/items", `{"name":"a"}`)
	rec := call(s, "DELETE", "/items/7", "")
	if rec.Code != http.StatusNotFound || errorOf(t, rec) != "not found" {
		t.Fatalf("delete missing: %d %s", rec.Code, rec.Body)
	}
	call(s, "DELETE", "/items/1", "")
	rec = call(s, "DELETE", "/items/1", "")
	if rec.Code != http.StatusNotFound || errorOf(t, rec) != "not found" {
		t.Fatalf("second delete: %d %s", rec.Code, rec.Body)
	}
}

func TestHiddenDeleteBadID(t *testing.T) {
	s := NewServer()
	for _, id := range []string{"x", "1.5", "%20"} {
		rec := call(s, "DELETE", "/items/"+id, "")
		if rec.Code != http.StatusBadRequest || errorOf(t, rec) != "bad id" {
			t.Fatalf("delete %q: %d %s", id, rec.Code, rec.Body)
		}
	}
}

func TestHiddenIDsNotReused(t *testing.T) {
	s := NewServer()
	call(s, "POST", "/items", `{"name":"a"}`)
	call(s, "POST", "/items", `{"name":"b"}`)
	call(s, "DELETE", "/items/2", "")
	rec := call(s, "POST", "/items", `{"name":"c"}`)
	var it Item
	if err := json.Unmarshal(rec.Body.Bytes(), &it); err != nil || it.ID != 3 {
		t.Fatalf("create after delete: %s", rec.Body)
	}
}

func TestRegressionExistingEndpoints(t *testing.T) {
	s := NewServer()
	if rec := call(s, "POST", "/items", `{}`); rec.Code != http.StatusBadRequest || errorOf(t, rec) != "name is required" {
		t.Fatalf("create without name: %d %s", rec.Code, rec.Body)
	}
	rec := call(s, "POST", "/items", `{"name":"pen"}`)
	if rec.Code != http.StatusCreated || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("create: %d %v", rec.Code, rec.Header())
	}
	if rec := call(s, "GET", "/items/1", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `{"id":1,"name":"pen"}`) {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}
	if rec := call(s, "GET", "/items/9", ""); rec.Code != http.StatusNotFound || errorOf(t, rec) != "not found" {
		t.Fatalf("get missing: %d %s", rec.Code, rec.Body)
	}
	if rec := call(s, "GET", "/items/x", ""); rec.Code != http.StatusBadRequest || errorOf(t, rec) != "bad id" {
		t.Fatalf("get bad id: %d %s", rec.Code, rec.Body)
	}
	if rec := call(s, "GET", "/items", ""); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `[{"id":1,"name":"pen"}]` {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	if rec := call(s, "PUT", "/items/1", ""); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("PUT: %d", rec.Code)
	}
}
