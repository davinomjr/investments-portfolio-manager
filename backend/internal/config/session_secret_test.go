package config

import (
	"strings"
	"testing"
)

func TestCheckSessionSecret(t *testing.T) {
	tests := []struct {
		name    string
		secret  string
		wantErr bool
	}{
		{name: "missing", secret: "", wantErr: true},
		{name: "31 bytes", secret: strings.Repeat("a", 31), wantErr: true},
		{name: "32 bytes", secret: strings.Repeat("a", 32)},
		{name: "16 two-byte characters", secret: strings.Repeat("é", 16)},
		{name: "32 bytes with outer spaces is not trimmed", secret: " " + strings.Repeat("a", 30) + " "},
		{name: "31 bytes with outer spaces", secret: " " + strings.Repeat("a", 29) + " ", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := CheckSessionSecret(tt.secret)
			if (err != nil) != tt.wantErr {
				t.Fatalf("CheckSessionSecret(%d bytes) error = %v, want error %v", len(tt.secret), err, tt.wantErr)
			}
			if err != nil && strings.Contains(err.Error(), tt.secret) && tt.secret != "" {
				t.Fatalf("error holds the secret: %v", err)
			}
		})
	}
}

func FuzzCheckSessionSecret(f *testing.F) {
	f.Add("")
	f.Add(strings.Repeat("a", 31))
	f.Add(strings.Repeat("a", 32))
	f.Fuzz(func(t *testing.T, secret string) {
		err := CheckSessionSecret(secret)
		if rejected := len(secret) < 32; rejected != (err != nil) {
			t.Fatalf("len %d: rejected = %v, error = %v", len(secret), rejected, err)
		}
		if err != nil && err != errSessionSecretShort {
			t.Fatalf("rejection is not the fixed message: %v", err)
		}
	})
}
