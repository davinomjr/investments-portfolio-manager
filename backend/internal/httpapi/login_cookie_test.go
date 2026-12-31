package httpapi

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"investments-portfolio-manager/backend/internal/auth"
	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/services"
)

// envCookieConfig loads the config the way the binary does, with AUTH_COOKIE_SECURE set to value.
// An empty value reads as unset.
func envCookieConfig(value string) func(*testing.T) config.Config {
	return func(t *testing.T) config.Config {
		t.Helper()
		t.Setenv("AUTH_JWT_SECRET", testJWTSecret)
		t.Setenv("AUTH_JWT_EXPIRY", "1h")
		t.Setenv("AUTH_COOKIE_SECURE", value)
		return config.Load()
	}
}

// cookieAttrs is the sorted attribute list of a session or device cookie, with Secure only when wanted.
func cookieAttrs(maxAge int, secure bool) []string {
	attrs := []string{"HttpOnly", fmt.Sprintf("Max-Age=%d", maxAge), "Path=/", "SameSite=Strict"}
	if secure {
		attrs = append(attrs, "Secure")
	}
	slices.Sort(attrs)
	return attrs
}

func TestLoginCookieSecureSetting(t *testing.T) {
	tests := []struct {
		name       string
		cfg        func(t *testing.T) config.Config
		wantSecure bool
	}{
		{"unset", envCookieConfig(""), true},
		{"false", envCookieConfig("false"), false},
		{"zero", envCookieConfig("0"), false},
		{"true", envCookieConfig("true"), true},
		{"typo", envCookieConfig("fasle"), true},
		{"config built without the field", func(*testing.T) config.Config { return loginTestCfg }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := tt.cfg(t)
			r := newLoginRig(t)
			r.gate = newLoginGate(cfg, r.clock.now, r.logs, r.compare)
			r.h = newRouter(services.New(newTestDB(t), cfg), cfg, r.gate)

			login := r.try(nil, loginTestPassword)
			if login.Code != http.StatusNoContent {
				t.Fatalf("login status = %d, want 204", login.Code)
			}
			logout := httptest.NewRecorder()
			r.h.ServeHTTP(logout, httptest.NewRequest(http.MethodPost, "/auth/logout", nil))
			if logout.Code != http.StatusNoContent {
				t.Fatalf("logout status = %d, want 204", logout.Code)
			}

			checks := []struct {
				label string
				rec   *httptest.ResponseRecorder
				name  string
				want  []string
			}{
				{"login session", login, sessionCookie, cookieAttrs(int(cfg.AuthJWTExpiry.Seconds()), tt.wantSecure)},
				{"login device", login, loginDeviceName, cookieAttrs(int(auth.DeviceCookieLifetime.Seconds()), tt.wantSecure)},
				{"logout session", logout, sessionCookie, cookieAttrs(0, tt.wantSecure)},
			}
			for _, c := range checks {
				if got := loginSetCookieAttrs(t, c.rec, c.name); !slices.Equal(got, c.want) {
					t.Errorf("%s attributes = %v, want %v", c.label, got, c.want)
				}
			}
		})
	}
}
