package app

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	sessionCookieName   = "pandaopds_session"
	sessionTokenVersion = "v1"
	// sessionLifetime bounds how long a signed web UI session stays valid.
	sessionLifetime = 180 * 24 * time.Hour
	// sessionRenewAfter keeps active sessions alive by re-signing older cookies.
	sessionRenewAfter = 30 * 24 * time.Hour
	// sessionClockSkew tolerates small clock differences between issuer and verifier.
	sessionClockSkew = 5 * time.Minute
)

// sessionKey derives the cookie signing key from the configured credentials, so
// rotating AUTH_USERNAME/AUTH_PASSWORD invalidates every stored web UI session.
func (s *Server) sessionKey() []byte {
	sum := sha256.Sum256([]byte(s.Settings.AuthUsername + "\x00" + s.Settings.AuthPassword))
	return sum[:]
}

func (s *Server) sessionSign(ts string) []byte {
	mac := hmac.New(sha256.New, s.sessionKey())
	mac.Write([]byte(sessionTokenVersion + "|" + ts))
	return mac.Sum(nil)
}

// sessionToken returns a signed, timestamped session value: base64url(ts).base64url(hmac).
func (s *Server) sessionToken(now time.Time) string {
	ts := strconv.FormatInt(now.Unix(), 10)
	return base64.RawURLEncoding.EncodeToString([]byte(ts)) + "." + base64.RawURLEncoding.EncodeToString(s.sessionSign(ts))
}

// parseSession verifies a session value and reports how long ago it was issued.
func (s *Server) parseSession(value string, now time.Time) (time.Duration, bool) {
	rawTS, rawSig, ok := strings.Cut(value, ".")
	if !ok {
		return 0, false
	}
	tsBytes, err := base64.RawURLEncoding.DecodeString(rawTS)
	if err != nil {
		return 0, false
	}
	ts, err := strconv.ParseInt(string(tsBytes), 10, 64)
	if err != nil {
		return 0, false
	}
	sig, err := base64.RawURLEncoding.DecodeString(rawSig)
	if err != nil {
		return 0, false
	}
	if !hmac.Equal(sig, s.sessionSign(strconv.FormatInt(ts, 10))) {
		return 0, false
	}
	age := now.Sub(time.Unix(ts, 0))
	if age < -sessionClockSkew || age > sessionLifetime {
		return 0, false
	}
	return age, true
}

// sessionFromRequest returns the session age when the request carries a valid cookie.
func (s *Server) sessionFromRequest(r *http.Request, now time.Time) (time.Duration, bool) {
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return 0, false
	}
	return s.parseSession(c.Value, now)
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, now time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    s.sessionToken(now),
		Path:     "/",
		MaxAge:   int(sessionLifetime.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   requestIsSecure(r),
	})
}

func clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   requestIsSecure(r),
	})
}

// logout drops the web UI session cookie. It is idempotent and requires no credentials.
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	clearSessionCookie(w, r)
	w.WriteHeader(http.StatusNoContent)
}

// browserRequest reports whether the request came from a browser engine (page fetch
// or native subresource) instead of a programmatic OPDS/API client.
func browserRequest(r *http.Request) bool {
	return r.Header.Get("X-Requested-With") == "XMLHttpRequest" || r.Header.Get("Sec-Fetch-Mode") != ""
}

func requestIsSecure(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	proto := r.Header.Get("X-Forwarded-Proto")
	if i := strings.IndexByte(proto, ','); i >= 0 {
		proto = proto[:i]
	}
	return strings.EqualFold(strings.TrimSpace(proto), "https")
}

// sameOriginHost reports whether a cross-origin guard passes for the given Origin
// header. Only the host is compared: TLS may terminate at a reverse proxy that
// does not forward the external scheme.
func sameOriginHost(r *http.Request, origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	return strings.EqualFold(normalizeHostPort(u.Host), normalizeHostPort(r.Host))
}

func normalizeHostPort(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	host = strings.TrimSuffix(host, ":80")
	return strings.TrimSuffix(host, ":443")
}
