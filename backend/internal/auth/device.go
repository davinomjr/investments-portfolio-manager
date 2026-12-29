package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"
)

// DeviceCookieLifetime is how long a device value stays known after it is issued or renewed.
const DeviceCookieLifetime = 180 * 24 * time.Hour

const (
	deviceVersion    = "v1"
	deviceIDBytes    = 16
	deviceKeyLabel   = "device-cookie-signing-key"
	deviceFieldCount = 4
)

// IssueDeviceCookie returns a signed device value expiring DeviceCookieLifetime after now.
// Pass an empty id for a new browser, or the id from CheckDeviceCookie to renew it.
func IssueDeviceCookie(secret string, now time.Time, id string) (string, error) {
	if secret == "" {
		return "", errors.New("empty device secret")
	}
	raw := make([]byte, deviceIDBytes)
	if id == "" {
		if _, err := rand.Read(raw); err != nil {
			return "", err
		}
		id = base64.RawURLEncoding.EncodeToString(raw)
	} else if decoded, err := base64.RawURLEncoding.DecodeString(id); err != nil || len(decoded) != deviceIDBytes {
		return "", errors.New("invalid device id")
	}
	expiry := strconv.FormatInt(now.Add(DeviceCookieLifetime).Unix(), 10)
	signed := deviceVersion + "." + id + "." + expiry
	sig := deviceMAC(secret, signed)
	return signed + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// CheckDeviceCookie returns the device id and true when value is a genuine, unexpired device value.
// Any other input returns an empty id and false; the reason is never reported.
func CheckDeviceCookie(secret, value string, now time.Time) (string, bool) {
	if secret == "" {
		return "", false
	}
	parts := strings.Split(value, ".")
	if len(parts) != deviceFieldCount || parts[0] != deviceVersion {
		return "", false
	}
	id, expiryText, sigText := parts[1], parts[2], parts[3]
	if decoded, err := base64.RawURLEncoding.DecodeString(id); err != nil || len(decoded) != deviceIDBytes {
		return "", false
	}
	sig, err := base64.RawURLEncoding.DecodeString(sigText)
	if err != nil {
		return "", false
	}
	signed := deviceVersion + "." + id + "." + expiryText
	if !hmac.Equal(sig, deviceMAC(secret, signed)) {
		return "", false
	}
	expiry, err := strconv.ParseInt(expiryText, 10, 64)
	if err != nil || now.Unix() >= expiry {
		return "", false
	}
	return id, true
}

// deviceMAC signs with a key derived from the session secret, so a device value
// cannot pass as a session token and the session secret is never used directly.
func deviceMAC(secret, message string) []byte {
	derive := hmac.New(sha256.New, []byte(secret))
	derive.Write([]byte(deviceKeyLabel))
	mac := hmac.New(sha256.New, derive.Sum(nil))
	mac.Write([]byte(message))
	return mac.Sum(nil)
}
