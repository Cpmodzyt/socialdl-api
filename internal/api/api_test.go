package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"socialdl-api/internal/downloader"
)

func testServer(t *testing.T, key string) (*Server, http.Handler) {
	t.Helper()
	dl := downloader.New("yt-dlp", "", t.TempDir(), 100, 600, 60)
	s := New(dl, key, t.TempDir(), 2)
	return s, s.Routes()
}

func get(t *testing.T, h http.Handler, path string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHealthNeedsNoAuth(t *testing.T) {
	_, h := testServer(t, "secret")
	rec := get(t, h, "/health", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "status") {
		t.Errorf("body = %q, want a status field", rec.Body.String())
	}
}

func TestAuthRejectsMissingKey(t *testing.T) {
	_, h := testServer(t, "secret")
	paths := []string{
		"/info?url=https://youtu.be/x",
		"/download?url=https://youtu.be/x",
		"/audio?url=https://youtu.be/x",
	}
	for _, path := range paths {
		rec := get(t, h, path, nil)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: status = %d, want 401", path, rec.Code)
		}
	}
}

func TestAuthAcceptsHeaderForms(t *testing.T) {
	_, h := testServer(t, "secret")
	cases := []map[string]string{
		{"X-API-Key": "secret"},
		{"Authorization": "Bearer secret"},
	}
	for _, hdr := range cases {
		rec := get(t, h, "/info?url=not-a-url", hdr)
		// Right key => pass auth, then fail on the bad URL itself.
		if rec.Code != http.StatusBadRequest {
			t.Errorf("headers %v: status = %d, want 400 for invalid url", hdr, rec.Code)
		}
	}
}

func TestInfoValidatesURL(t *testing.T) {
	_, h := testServer(t, "")
	cases := []struct {
		path string
		want int
	}{
		{"/info", http.StatusBadRequest},               // missing
		{"/info?url=ftp://x", http.StatusBadRequest},   // bad scheme
		{"/info?url=not-a-url", http.StatusBadRequest}, // no scheme/host
	}
	for _, c := range cases {
		rec := get(t, h, c.path, nil)
		if rec.Code != c.want {
			t.Errorf("%s: status = %d, want %d", c.path, rec.Code, c.want)
		}
	}
}

func TestOpenAccessWhenNoKeyConfigured(t *testing.T) {
	_, h := testServer(t, "")
	rec := get(t, h, "/info?url=nope", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}
