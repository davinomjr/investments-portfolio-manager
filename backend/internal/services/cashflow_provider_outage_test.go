package services

import (
	"database/sql"
	"testing"
	"time"
)

func TestProviderOutageFetch(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	ago := func(days int) sql.NullString {
		return sql.NullString{String: now.Add(-time.Duration(days) * 24 * time.Hour).Format(time.RFC3339), Valid: true}
	}
	unknown := sql.NullString{}
	tests := []struct {
		name     string
		itemID   string
		provider string
		last     sql.NullString
		want     bool
	}{
		{name: "provider account fetched yesterday keeps the window", itemID: "item-p", provider: "item-p", last: ago(1)},
		{name: "provider account fetched 59 days ago keeps the window", itemID: "item-p", provider: "item-p", last: ago(59)},
		{name: "provider account silent for 90 days fetches in full", itemID: "item-p", provider: "item-p", last: ago(90), want: true},
		{name: "provider account never fetched fetches in full", itemID: "item-p", provider: "item-p", last: unknown, want: true},
		{name: "bank account silent for 90 days keeps the window", itemID: "item-b", provider: "item-p", last: ago(90)},
		{name: "no provider configured keeps the window", itemID: "item-b", last: ago(90)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := providerTestService([]string{tt.itemID}, tt.provider)
			svc.now = func() time.Time { return now }
			if got := svc.providerOutageFetch(tt.itemID, tt.last); got != tt.want {
				t.Errorf("providerOutageFetch=%v, want %v", got, tt.want)
			}
		})
	}
}
