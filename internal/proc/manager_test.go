package proc

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandleKillRejectsCrossSiteRequests(t *testing.T) {
	cases := []struct {
		name, contentType, origin string
	}{
		{"text/plain simple request", "text/plain", ""},
		{"form simple request", "application/x-www-form-urlencoded", ""},
		{"other origin", "application/json", "https://evil.example"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7070/kill", strings.NewReader(`{"pid":1}`))
			r.Header.Set("Content-Type", tc.contentType)
			if tc.origin != "" {
				r.Header.Set("Origin", tc.origin)
			}
			w := httptest.NewRecorder()
			HandleKill(w, r)
			if w.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", w.Code)
			}
		})
	}
}

func TestSameOrigin(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7070/kill", nil)
	if !sameOrigin(r) {
		t.Fatal("no Origin header should be allowed")
	}
	r.Header.Set("Origin", "http://127.0.0.1:7070")
	if !sameOrigin(r) {
		t.Fatal("same origin should be allowed")
	}
	r.Header.Set("Origin", "http://localhost:3000")
	if sameOrigin(r) {
		t.Fatal("dev origin must be refused outside development")
	}
}
