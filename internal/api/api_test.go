package api

import (
	"net/http"
	"testing"
)

func TestUnknownAPIPathIsJSON404(t *testing.T) {
	e := newEnv(t)
	rec := e.do(http.MethodGet, "/_glim/api/nope", nil, nil, nil)
	if rec.Code != 404 || jsonBody(t, rec)["code"] != "not_found" {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("API responses must be no-store")
	}
}

func TestProtectedEndpointNeedsSession(t *testing.T) {
	e := newEnv(t)
	if rec := e.do(http.MethodGet, "/_glim/api/session", nil, nil, nil); rec.Code != 401 {
		t.Fatalf("no cookie = %d", rec.Code)
	}
	bogus := e.do(http.MethodGet, "/_glim/api/session", nil, nil, map[string]string{"Cookie": cookieName + "=bogus"})
	if bogus.Code != 401 {
		t.Fatalf("bogus cookie = %d", bogus.Code)
	}
	s := e.signIn("sam@example.com")
	rec := e.do(http.MethodGet, "/_glim/api/session", nil, &s, nil)
	if rec.Code != 200 {
		t.Fatalf("session = %d %s", rec.Code, rec.Body.String())
	}
	b := jsonBody(t, rec)
	if b["csrf"] != s.CSRF || b["user"].(map[string]any)["email"] != "sam@example.com" {
		t.Fatalf("body = %v", b)
	}
}

func TestMutationsNeedCSRFAndSameOrigin(t *testing.T) {
	e := newEnv(t)
	s := e.signIn("sam@example.com")
	for name, hdr := range map[string]map[string]string{
		"missing csrf":   {"X-Glim-CSRF": ""},
		"wrong csrf":     {"X-Glim-CSRF": "nope"},
		"foreign origin": {"Origin": "https://evil.example"},
		"null origin":    {"Origin": "null"},
	} {
		if rec := e.do(http.MethodPost, "/_glim/api/logout", nil, &s, hdr); rec.Code != 403 {
			t.Errorf("%s = %d, want 403", name, rec.Code)
		}
	}
	if rec := e.do(http.MethodPost, "/_glim/api/logout", nil, &s, nil); rec.Code != 204 {
		t.Fatalf("logout = %d", rec.Code)
	}
	if rec := e.do(http.MethodGet, "/_glim/api/session", nil, &s, nil); rec.Code != 401 {
		t.Fatalf("after logout = %d", rec.Code)
	}
}

func TestOriginViaTrustedForwardedHost(t *testing.T) {
	e := newEnv(t)
	s := e.signIn("sam@example.com")
	proxied := map[string]string{
		"RemoteAddr":       "172.18.0.2:5555",
		"Host":             "127.0.0.1:8787",
		"X-Forwarded-Host": "glim.example.com",
	}
	if rec := e.do(http.MethodPost, "/_glim/api/logout", nil, &s, proxied); rec.Code != 204 {
		t.Fatalf("proxied logout = %d %s", rec.Code, rec.Body.String())
	}
	s2, _ := e.db.CreateSession(t.Context(), s.User)
	spoofed := map[string]string{
		"RemoteAddr":       "203.0.113.7:5555",
		"Host":             "127.0.0.1:8787",
		"X-Forwarded-Host": "glim.example.com",
	}
	if rec := e.do(http.MethodPost, "/_glim/api/logout", nil, &s2, spoofed); rec.Code != 403 {
		t.Fatalf("untrusted X-Forwarded-Host = %d, want 403", rec.Code)
	}
}

// A reverse proxy that rewrites Host to the upstream and sends no
// X-Forwarded-Host (nginx's default proxy_pass) must still accept requests
// whose Origin is the configured public domain.
func TestOriginMatchesConfiguredDomainBehindHostRewritingProxy(t *testing.T) {
	rewritten := map[string]string{"RemoteAddr": "127.0.0.1:5555", "Host": "127.0.0.1:8787"}

	bare := newEnv(t)
	s := bare.signIn("sam@example.com")
	if rec := bare.do(http.MethodPost, "/_glim/api/logout", nil, &s, rewritten); rec.Code != 403 {
		t.Fatalf("without a configured domain = %d, want 403", rec.Code)
	}

	e := newEnvWith(t, func(d *Deps) { d.PublicHost = "glim.example.com" })
	s = e.signIn("sam@example.com")
	if rec := e.do(http.MethodPost, "/_glim/api/logout", nil, &s, rewritten); rec.Code != 204 {
		t.Fatalf("Origin = configured domain = %d, want 204 (%s)", rec.Code, rec.Body.String())
	}
	s2, _ := e.db.CreateSession(t.Context(), s.User)
	foreign := map[string]string{"RemoteAddr": "127.0.0.1:5555", "Host": "127.0.0.1:8787", "Origin": "https://evil.example"}
	if rec := e.do(http.MethodPost, "/_glim/api/logout", nil, &s2, foreign); rec.Code != 403 {
		t.Fatalf("foreign origin with configured domain = %d, want 403", rec.Code)
	}
}
