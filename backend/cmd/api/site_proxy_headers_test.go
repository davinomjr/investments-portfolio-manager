package main

import (
	"net/http"
	"os"
	"testing"
)

// The site's /api proxy must forward a chunked body and an Expect header. Each write is followed by a read
// of the stored move, so a body that arrived empty fails the test even when the write answers 200.
func TestSiteChunkedAndExpectWrites(t *testing.T) {
	serverJS := os.Getenv(siteServerEnv)
	if serverJS == "" {
		t.Skipf("set %s to the built site's server.js to run", siteServerEnv)
	}
	backend := startSiteBackend(t)
	site := startSite(t, serverJS, backend.base)
	site.login()
	site.expectStatus(http.MethodGet, siteSummary, "", http.StatusOK)
	rows := ownRows(t, site, 2)
	tests := []struct {
		name    string
		id      string
		chunked bool
		expect  bool
	}{
		{name: "chunked", id: rows[0], chunked: true},
		{name: "expect", id: rows[1], expect: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, out := rawRequest(t, site, http.MethodPatch, "/transactions/"+tt.id+"/override", siteMoveBody, tt.chunked, tt.expect)
			if status != http.StatusOK {
				t.Fatalf("write status = %d, want 200: %s", status, out)
			}
			if got := storedMove(t, site, tt.id); got != siteMoveType {
				t.Fatalf("stored move type = %q, want %q", got, siteMoveType)
			}
		})
	}
}
