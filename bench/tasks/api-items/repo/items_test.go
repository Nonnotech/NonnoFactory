package items

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func do(t *testing.T, s *Server, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func TestCreateAndGet(t *testing.T) {
	s := NewServer()
	if rec := do(t, s, "POST", "/items", `{"name":"pen"}`); rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	rec := do(t, s, "GET", "/items/1", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"pen"`) {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}
}

func TestDelete(t *testing.T) {
	s := NewServer()
	do(t, s, "POST", "/items", `{"name":"pen"}`)
	if rec := do(t, s, "DELETE", "/items/1", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, s, "GET", "/items/1", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("get after delete: %d", rec.Code)
	}
}
