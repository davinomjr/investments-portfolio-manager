package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	testDeviceSecret = "test-session-secret-aaaaaaaaaaaaaaaa"
	testOtherSecret  = "test-other-secret-bbbbbbbbbbbbbbbbbb"
)

var testNow = time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)

func issueForTest(t testing.TB, secret string, now time.Time, id string) string {
	t.Helper()
	value, err := IssueDeviceCookie(secret, now, id)
	if err != nil {
		t.Fatalf("IssueDeviceCookie: %v", err)
	}
	return value
}

func signedSessionToken(t testing.TB, secret string) string {
	t.Helper()
	token, err := GenerateToken(secret, 1, time.Hour)
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	return token
}

func replacePart(value string, index int, replacement string) string {
	parts := strings.Split(value, ".")
	parts[index] = replacement
	return strings.Join(parts, ".")
}

// signedWithSessionSecret builds a value the way a naive implementation would, using the session secret directly.
func signedWithSessionSecret(secret string, now time.Time) string {
	id := base64.RawURLEncoding.EncodeToString(make([]byte, deviceIDBytes))
	expiry := strconv.FormatInt(now.Add(DeviceCookieLifetime).Unix(), 10)
	signed := deviceVersion + "." + id + "." + expiry
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(signed))
	return signed + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func TestDeviceCookieExpiry(t *testing.T) {
	expiry := testNow.Add(180 * 24 * time.Hour)
	tests := []struct {
		name   string
		now    time.Time
		wantOK bool
	}{
		{"issued now", testNow, true},
		{"one second before expiry", expiry.Add(-time.Second), true},
		{"at expiry", expiry, false},
		{"after expiry", expiry.Add(time.Hour), false},
	}
	value := issueForTest(t, testDeviceSecret, testNow, "")
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id, ok := CheckDeviceCookie(testDeviceSecret, value, tt.now)
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tt.wantOK)
			}
			if ok && id == "" {
				t.Fatal("valid value returned an empty id")
			}
		})
	}
}

func TestDeviceCookieRenewalKeepsID(t *testing.T) {
	first := issueForTest(t, testDeviceSecret, testNow, "")
	id, ok := CheckDeviceCookie(testDeviceSecret, first, testNow)
	if !ok {
		t.Fatal("first value should be known")
	}
	later := testNow.Add(90 * 24 * time.Hour)
	renewed := issueForTest(t, testDeviceSecret, later, id)

	gotID, ok := CheckDeviceCookie(testDeviceSecret, renewed, later)
	if !ok {
		t.Fatal("renewed value should be known")
	}
	if gotID != id {
		t.Fatalf("renewed id = %q, want %q", gotID, id)
	}
	if _, ok := CheckDeviceCookie(testDeviceSecret, renewed, testNow.Add(DeviceCookieLifetime+time.Hour)); !ok {
		t.Fatal("renewed value should outlive the original expiry")
	}
	if _, ok := CheckDeviceCookie(testDeviceSecret, first, testNow.Add(DeviceCookieLifetime+time.Hour)); ok {
		t.Fatal("original value should have expired")
	}
}

func TestDeviceCookieRejectsInvalidInput(t *testing.T) {
	valid := issueForTest(t, testDeviceSecret, testNow, "")
	parts := strings.Split(valid, ".")
	otherID := base64.RawURLEncoding.EncodeToString([]byte("0123456789abcdef"))
	tests := []struct {
		name  string
		value string
	}{
		{"empty", ""},
		{"version altered", replacePart(valid, 0, "v2")},
		{"id altered", replacePart(valid, 1, otherID)},
		{"expiry altered", replacePart(valid, 2, strconv.FormatInt(testNow.Add(400*24*time.Hour).Unix(), 10))},
		{"signature altered", replacePart(valid, 3, base64.RawURLEncoding.EncodeToString(make([]byte, sha256.Size)))},
		{"part missing", strings.Join(parts[:3], ".")},
		{"part added", valid + ".extra"},
		{"other version", replacePart(valid, 0, "v0")},
		{"signed with another secret", issueForTest(t, testOtherSecret, testNow, "")},
		{"signed with session secret itself", signedWithSessionSecret(testDeviceSecret, testNow)},
		{"session token", signedSessionToken(t, testDeviceSecret)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id, ok := CheckDeviceCookie(testDeviceSecret, tt.value, testNow)
			if ok {
				t.Fatalf("value accepted with id %q", id)
			}
			if id != "" {
				t.Fatalf("rejected value returned id %q", id)
			}
		})
	}
}

func TestDeviceCookieEmptySecret(t *testing.T) {
	if _, err := IssueDeviceCookie("", testNow, ""); err == nil {
		t.Fatal("IssueDeviceCookie with empty secret should fail")
	}
	valid := issueForTest(t, testDeviceSecret, testNow, "")
	if _, ok := CheckDeviceCookie("", valid, testNow); ok {
		t.Fatal("CheckDeviceCookie with empty secret should not accept")
	}
}

func TestDeviceCookieIssueRejectsBadID(t *testing.T) {
	tests := []struct {
		name string
		id   string
	}{
		{"not base64url", "!!!!"},
		{"too short", base64.RawURLEncoding.EncodeToString([]byte("short"))},
		{"padded form", base64.URLEncoding.EncodeToString(make([]byte, deviceIDBytes))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := IssueDeviceCookie(testDeviceSecret, testNow, tt.id); err == nil {
				t.Fatal("expected error for invalid id")
			}
		})
	}
}

func TestDeviceCookieNewIDsDiffer(t *testing.T) {
	first := issueForTest(t, testDeviceSecret, testNow, "")
	second := issueForTest(t, testDeviceSecret, testNow, "")
	firstID, _ := CheckDeviceCookie(testDeviceSecret, first, testNow)
	secondID, _ := CheckDeviceCookie(testDeviceSecret, second, testNow)
	if firstID == secondID {
		t.Fatalf("two new devices got the same id %q", firstID)
	}
}

func TestDeviceCookieRefusedAsSessionToken(t *testing.T) {
	value := issueForTest(t, testDeviceSecret, testNow, "")
	if _, err := ValidateToken(testDeviceSecret, value); err == nil {
		t.Fatal("ValidateToken accepted a device value")
	}
}

func TestDeviceCookieUnknownStringsNeverPanic(t *testing.T) {
	inputs := []string{"v1", "v1..", "v1.....", "....", "v1.a.b.c", "v1.\x00.1.2"}
	for _, input := range inputs {
		if _, ok := CheckDeviceCookie(testDeviceSecret, input, testNow); ok {
			t.Fatalf("input %q accepted", input)
		}
	}
}

func FuzzCheckDeviceCookie(f *testing.F) {
	f.Add(issueForTest(f, testDeviceSecret, testNow, ""))
	f.Add("v1.a.b.c")
	f.Fuzz(func(t *testing.T, value string) {
		id, ok := CheckDeviceCookie(testDeviceSecret, value, testNow)
		if !ok {
			if id != "" {
				t.Fatalf("rejected value returned id %q", id)
			}
			return
		}
		decoded, err := base64.RawURLEncoding.DecodeString(id)
		if err != nil || len(decoded) != deviceIDBytes {
			t.Fatalf("accepted value returned malformed id %q", id)
		}
	})
}

func TestDeviceCookieLifetimeIs180Days(t *testing.T) {
	value := issueForTest(t, testDeviceSecret, testNow, "")
	parts := strings.Split(value, ".")
	expiry, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil {
		t.Fatalf("expiry field: %v", err)
	}
	const wantSeconds = 15552000 // 180 * 86400
	if got := expiry - testNow.Unix(); got != wantSeconds {
		t.Fatalf("lifetime = %d seconds, want %d", got, wantSeconds)
	}
}

func TestDeviceCookieSignatureSpellingsRefused(t *testing.T) {
	valid := issueForTest(t, testDeviceSecret, testNow, "")
	parts := strings.Split(valid, ".")
	sig := parts[3]
	last := sig[len(sig)-1:]
	var refused []string
	for _, c := range base64URLAlphabet {
		if string(c) == last {
			continue
		}
		refused = append(refused, sig[:len(sig)-1]+string(c))
	}
	extra := []string{sig + "\n", sig + "\r", sig + "=", sig + "=="}
	for _, variant := range append(refused, extra...) {
		value := strings.Join(append(parts[:3:3], variant), ".")
		if _, ok := CheckDeviceCookie(testDeviceSecret, value, testNow); ok {
			t.Fatalf("signature spelling %q accepted", variant)
		}
	}
}

const base64URLAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"

func TestDeviceCookieAnySingleCharacterChangeRefused(t *testing.T) {
	valid := issueForTest(t, testDeviceSecret, testNow, "")
	alphabet := base64URLAlphabet + "."
	for pos := 0; pos < len(valid); pos++ {
		for _, c := range alphabet {
			if byte(c) == valid[pos] {
				continue
			}
			mutated := valid[:pos] + string(c) + valid[pos+1:]
			if id, ok := CheckDeviceCookie(testDeviceSecret, mutated, testNow); ok {
				t.Fatalf("change at %d to %q accepted with id %q", pos, c, id)
			}
		}
	}
}

func FuzzDeviceCookieSingleByteChangeRefused(f *testing.F) {
	valid := issueForTest(f, testDeviceSecret, testNow, "")
	f.Add(0, byte('x'))
	f.Add(len(valid)-1, byte('A'))
	f.Fuzz(func(t *testing.T, pos int, b byte) {
		if pos < 0 {
			pos = -pos
		}
		pos %= len(valid)
		if valid[pos] == b {
			return
		}
		mutated := valid[:pos] + string([]byte{b}) + valid[pos+1:]
		if _, ok := CheckDeviceCookie(testDeviceSecret, mutated, testNow); ok {
			t.Fatalf("byte %d changed to %#x accepted", pos, b)
		}
	})
}
