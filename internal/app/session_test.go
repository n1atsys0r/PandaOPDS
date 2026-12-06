package app

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newSessionTestServer(t *testing.T, username, password string) *Server {
	t.Helper()
	base := t.TempDir()
	cfg := loadTestSettings(base)
	cfg.ArchiveStateDir = filepath.Join(base, "state")
	cfg.AuthUsername = username
	cfg.AuthPassword = password
	s, err := New(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func sessionCall(s *Server, method, path string, headers map[string]string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	s.Handler().ServeHTTP(rec, req)
	return rec
}

func sessionCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookieName && c.Value != "" {
			return c
		}
	}
	return nil
}

func TestWebUISessionCookieIssuedForBrowserRequests(t *testing.T) {
	s := newSessionTestServer(t, "admin", "password123")
	auth := "Basic " + basicAuthValue("admin", "password123")

	rec := sessionCall(s, http.MethodGet, "/api/status", map[string]string{
		"Authorization":    auth,
		"X-Requested-With": "XMLHttpRequest",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	cookie := sessionCookie(t, rec)
	if cookie == nil {
		t.Fatalf("expected %s cookie, headers=%v", sessionCookieName, rec.Header())
	}
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" || cookie.MaxAge != int(sessionLifetime.Seconds()) {
		t.Fatalf("unexpected cookie attributes: %+v", cookie)
	}
	if cookie.Secure {
		t.Fatalf("plain HTTP cookie must not be Secure")
	}

	rec = sessionCall(s, http.MethodGet, "/api/status", map[string]string{
		"Authorization":     auth,
		"X-Requested-With":  "XMLHttpRequest",
		"X-Forwarded-Proto": "https",
	})
	if cookie := sessionCookie(t, rec); cookie == nil || !cookie.Secure {
		t.Fatalf("expected Secure cookie behind TLS-terminating proxy, got %+v", cookie)
	}
}

func TestWebUISessionCookieAuthorizesNativeRequests(t *testing.T) {
	s := newSessionTestServer(t, "admin", "password123")
	login := sessionCall(s, http.MethodGet, "/api/status", map[string]string{
		"Authorization":    "Basic " + basicAuthValue("admin", "password123"),
		"X-Requested-With": "XMLHttpRequest",
	})
	cookie := sessionCookie(t, login)
	if cookie == nil {
		t.Fatalf("login did not issue a session cookie")
	}
	onlyCookie := map[string]string{"Cookie": sessionCookieName + "=" + cookie.Value}

	for _, path := range []string{"/api/status", "/api/config/edit", "/opds/progression/81/DEADBEEF"} {
		rec := sessionCall(s, http.MethodGet, path, onlyCookie)
		if rec.Code == http.StatusUnauthorized {
			t.Fatalf("%s rejects a valid cookie session: %s", path, rec.Body.String())
		}
	}
}

func TestWebUISessionCookieSlidingRenewal(t *testing.T) {
	s := newSessionTestServer(t, "admin", "password123")
	now := time.Now()

	old := s.sessionToken(now.Add(-40 * 24 * time.Hour))
	rec := sessionCall(s, http.MethodGet, "/api/status", map[string]string{"Cookie": sessionCookieName + "=" + old})
	if rec.Code != http.StatusOK {
		t.Fatalf("40 day old session rejected: %d %s", rec.Code, rec.Body.String())
	}
	renewed := sessionCookie(t, rec)
	if renewed == nil || renewed.Value == old {
		t.Fatalf("expected renewed session cookie for a 40 day old session")
	}
	if age, ok := s.parseSession(renewed.Value, now); !ok || age > time.Minute {
		t.Fatalf("renewed session not freshly issued: age=%v ok=%v", age, ok)
	}

	expired := s.sessionToken(now.Add(-200 * 24 * time.Hour))
	rec = sessionCall(s, http.MethodGet, "/api/status", map[string]string{"Cookie": sessionCookieName + "=" + expired})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for a 200 day old session, got %d", rec.Code)
	}

	fresh := s.sessionToken(now)
	tampered := fresh[:len(fresh)-2] + "AA"
	rec = sessionCall(s, http.MethodGet, "/api/status", map[string]string{"Cookie": sessionCookieName + "=" + tampered})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for a tampered session, got %d", rec.Code)
	}
}

func TestWebUIChallengeOnlyForProgrammaticClients(t *testing.T) {
	s := newSessionTestServer(t, "admin", "password123")

	rec := sessionCall(s, http.MethodGet, "/opds/v1.2", nil)
	if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") == "" {
		t.Fatalf("OPDS client must get a challenge, status=%d headers=%v", rec.Code, rec.Header())
	}

	rec = sessionCall(s, http.MethodGet, "/opds/v1.2", map[string]string{"Sec-Fetch-Mode": "cors", "Sec-Fetch-Dest": "image"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("browser request status=%d, want 401", rec.Code)
	}
	if got := rec.Header().Get("WWW-Authenticate"); got != "" {
		t.Fatalf("browser request must not be challenged, got %q", got)
	}

	rec = sessionCall(s, http.MethodGet, "/opds/progression/81/DEADBEEF", map[string]string{"X-Requested-With": "XMLHttpRequest"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("progression status=%d, want 401", rec.Code)
	}
	if got := rec.Header().Get("WWW-Authenticate"); got != "" {
		t.Fatalf("web UI progression request must not be challenged, got %q", got)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/opds-authentication+json") {
		t.Fatalf("expected OPDS authentication document, content-type=%q", ct)
	}

	rec = sessionCall(s, http.MethodGet, "/opds/progression/81/DEADBEEF", nil)
	if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") == "" {
		t.Fatalf("OPDS client progression must still be challenged, status=%d headers=%v", rec.Code, rec.Header())
	}

	rec = sessionCall(s, http.MethodGet, "/apple-touch-icon.png", nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("apple-touch-icon status=%d, want 204", rec.Code)
	}
}

func TestWebUILogoutClearsSessionCookie(t *testing.T) {
	s := newSessionTestServer(t, "admin", "password123")
	login := sessionCall(s, http.MethodGet, "/api/status", map[string]string{
		"Authorization":    "Basic " + basicAuthValue("admin", "password123"),
		"X-Requested-With": "XMLHttpRequest",
	})
	cookie := sessionCookie(t, login)
	if cookie == nil {
		t.Fatalf("login did not issue a session cookie")
	}

	rec := sessionCall(s, http.MethodPost, "/api/logout", map[string]string{"Cookie": sessionCookieName + "=" + cookie.Value})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("logout status=%d body=%s", rec.Code, rec.Body.String())
	}
	cleared := false
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookieName && (c.Value == "" || c.MaxAge < 0) {
			cleared = true
		}
	}
	if !cleared {
		t.Fatalf("logout did not clear the cookie: %v", rec.Header())
	}

	// The session value is stateless: logout clears the cookie, and revocation is
	// bounded by sessionLifetime or by rotating AUTH_PASSWORD (which changes the
	// signing key). An unauthenticated follow-up must still be rejected.
	rec = sessionCall(s, http.MethodGet, "/api/status", map[string]string{"Cookie": sessionCookieName + "="})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("empty session cookie status=%d, want 401", rec.Code)
	}
}

func TestWebUICookieSessionRejectsCrossOriginWrites(t *testing.T) {
	s := newSessionTestServer(t, "admin", "password123")
	login := sessionCall(s, http.MethodGet, "/api/status", map[string]string{
		"Authorization":    "Basic " + basicAuthValue("admin", "password123"),
		"X-Requested-With": "XMLHttpRequest",
	})
	cookie := sessionCookie(t, login)
	if cookie == nil {
		t.Fatalf("login did not issue a session cookie")
	}
	onlyCookie := map[string]string{
		"Cookie":           sessionCookieName + "=" + cookie.Value,
		"X-Requested-With": "XMLHttpRequest",
	}

	rec := sessionCall(s, http.MethodPost, "/api/circuit/reset", map[string]string{
		"Cookie":           onlyCookie["Cookie"],
		"X-Requested-With": onlyCookie["X-Requested-With"],
		"Origin":           "https://evil.example",
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin cookie write status=%d body=%s, want 403", rec.Code, rec.Body.String())
	}

	rec = sessionCall(s, http.MethodPost, "/api/circuit/reset", map[string]string{
		"Cookie":           onlyCookie["Cookie"],
		"X-Requested-With": onlyCookie["X-Requested-With"],
		"Origin":           "https://example.com",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("same-origin cookie write status=%d body=%s, want 200", rec.Code, rec.Body.String())
	}

	// Header credentials are immune to the cross-origin guard.
	rec = sessionCall(s, http.MethodPost, "/api/circuit/reset", map[string]string{
		"Authorization":    "Basic " + basicAuthValue("admin", "password123"),
		"X-Requested-With": "XMLHttpRequest",
		"Origin":           "https://evil.example",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("header-authenticated write status=%d, want 200", rec.Code)
	}
}

func TestWebUISessionCookieNotIssuedWhenAuthDisabled(t *testing.T) {
	base := t.TempDir()
	cfg := loadTestSettings(base)
	cfg.ArchiveStateDir = filepath.Join(base, "state")
	s, err := New(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	rec := sessionCall(s, http.MethodGet, "/api/status", map[string]string{"X-Requested-With": "XMLHttpRequest"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if cookie := sessionCookie(t, rec); cookie != nil {
		t.Fatalf("expected no session cookie when auth is disabled, got %+v", cookie)
	}
}

func basicAuthValue(username, password string) string {
	return base64.StdEncoding.EncodeToString([]byte(username + ":" + password))
}
