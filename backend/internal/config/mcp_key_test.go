package config

import (
	"strings"
	"testing"
)

const mcpTestHex = "0123456789ABCDEFabcdef0123456789ABCDEFabcdef0123456789ABCDEFabcd"

func TestParseMCPKey(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		want    string
		wantErr bool
	}{
		{"absent", "", "", false},
		{"valid lower-cased", mcpTestHex, strings.ToLower(mcpTestHex), false},
		{"short", mcpTestHex[:63], "", true},
		{"long", mcpTestHex + "0", "", true},
		{"not hex", strings.Repeat("g", 64), "", true},
		{"spaces", " " + mcpTestHex[:63], "", true},
		{"trailing newline", mcpTestHex + "\n", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseMCPKey(tt.raw)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("hash = %q, want %q", got, tt.want)
			}
			if err != nil && tt.raw != "" && strings.Contains(err.Error(), tt.raw) {
				t.Errorf("error carries the value: %v", err)
			}
		})
	}
}

func FuzzParseMCPKey(f *testing.F) {
	f.Add(mcpTestHex)
	f.Add("")
	f.Add("abc")
	f.Fuzz(func(t *testing.T, raw string) {
		got, err := parseMCPKey(raw)
		if err != nil {
			if got != "" {
				t.Fatalf("error with hash %q", got)
			}
			return
		}
		if raw == "" {
			if got != "" {
				t.Fatalf("empty variable gave hash %q", got)
			}
			return
		}
		if !mcpKeyShape.MatchString(got) || got != strings.ToLower(got) {
			t.Fatalf("accepted %q as hash %q", raw, got)
		}
	})
}
