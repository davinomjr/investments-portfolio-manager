package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	"golang.org/x/crypto/bcrypt"

	"investments-portfolio-manager/backend/internal/auth"
	"investments-portfolio-manager/backend/internal/config"
)

const (
	loginBodyLimit   = 4 << 10
	sessionCookie    = "auth_token"
	loginDeviceName  = "device_token"
	loginRefusedText = "too many login attempts"
)

// loginGate is what login depends on. New builds the real one; tests build their own.
type loginGate struct {
	secret  string
	now     func() time.Time
	limit   *loginLimit
	logs    *loginLog
	compare func(password string) bool
}

// newLoginGate returns the gate for cfg. The clock, the log and the comparison are parameters so tests can replace them.
func newLoginGate(cfg config.Config, now func() time.Time, logs *loginLog, compare func(string) bool) *loginGate {
	return &loginGate{secret: cfg.AuthJWTSecret, now: now, limit: newLoginLimit(now), logs: logs, compare: compare}
}

// bcryptCompare checks a password against the configured hash.
func bcryptCompare(hash string) func(string) bool {
	return func(password string) bool {
		return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
	}
}

// deviceFrom returns the id of a genuine device cookie; any other value is an unknown device, id "".
func (g *loginGate) deviceFrom(r *http.Request) (string, bool) {
	c, err := r.Cookie(loginDeviceName)
	if err != nil {
		return "", false
	}
	return auth.CheckDeviceCookie(g.secret, c.Value, g.now())
}

// handleLogin counts every attempt with a valid body before comparing the password. A refused attempt
// is answered before the comparison, so a known device waiting out its limit cannot be checked either.
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	g := s.login
	// Read here, not with MaxBytesReader: the connection stays whole, so the proxy can pass the 413 on.
	raw, err := io.ReadAll(io.LimitReader(r.Body, loginBodyLimit+1))
	if err != nil {
		writeErr(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if len(raw) > loginBodyLimit {
		writeErr(w, "request body too large", http.StatusRequestEntityTooLarge)
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || body.Password == "" {
		writeErr(w, "invalid request body", http.StatusBadRequest)
		return
	}
	device, known := g.deviceFrom(r)
	level, left, ok := g.limit.start(device)
	if !ok {
		g.logs.refusal(known, 1)
		// Rounded up, so a wait with a fraction of a second left still says 1, never 0.
		seconds := int64((left + time.Second - 1) / time.Second)
		w.Header().Set("Retry-After", strconv.FormatInt(seconds, 10))
		writeErr(w, loginRefusedText, http.StatusTooManyRequests)
		return
	}
	if !g.compare(body.Password) {
		g.logs.wrongAttempt(known, level)
		writeErr(w, "invalid password", http.StatusUnauthorized)
		return
	}
	token, err := auth.GenerateToken(g.secret, s.Config.DefaultUserID, s.Config.AuthJWTExpiry)
	if err != nil {
		writeErr(w, "failed to generate token", http.StatusInternalServerError)
		return
	}
	deviceValue, err := auth.IssueDeviceCookie(g.secret, g.now(), device)
	if err != nil {
		writeErr(w, "failed to generate device token", http.StatusInternalServerError)
		return
	}
	g.limit.succeed(device)
	g.logs.success(known, level)
	http.SetCookie(w, s.authCookie(sessionCookie, token, int(s.Config.AuthJWTExpiry.Seconds())))
	http.SetCookie(w, s.authCookie(loginDeviceName, deviceValue, int(auth.DeviceCookieLifetime.Seconds())))
	w.WriteHeader(http.StatusNoContent)
}

// authCookie is the only place the session and device cookies get their attributes. Over plain HTTP a browser
// refuses to replace a Secure cookie with one that is not, so logout's clearing cookie comes from here too.
func (s *Server) authCookie(name, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		Secure:   !s.Config.InsecureCookies,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   maxAge,
	}
}
