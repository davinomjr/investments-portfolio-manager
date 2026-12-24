package services

import (
	"context"
	"reflect"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/models"
)

func providerTestService(listed []string, providerID string) *Service {
	return &Service{Config: config.Config{
		PluggyItemIDs: listed,
		Cashflow:      config.CashflowConfig{ProviderItemID: providerID},
	}}
}

func TestProviderItemHeldAndNotListed(t *testing.T) {
	tests := []struct {
		name        string
		listed      []string
		providerID  string
		wantHeld    string
		wantNotList bool
	}{
		{name: "not configured", listed: []string{"item-a"}},
		{name: "configured and listed is held", listed: []string{"item-a", "item-p"}, providerID: "item-p", wantHeld: "item-p"},
		{name: "configured but not listed", listed: []string{"item-a"}, providerID: "item-p", wantNotList: true},
		{name: "configured with an empty list", providerID: "item-p", wantNotList: true},
		{name: "provider the only listed item", listed: []string{"item-p"}, providerID: "item-p", wantHeld: "item-p"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := providerTestService(tt.listed, tt.providerID)
			svc.DB = providerStateDB(t)
			state, err := svc.providerStateOn(context.Background(), svc.DB)
			if err != nil {
				t.Fatalf("providerStateOn: %v", err)
			}
			if state.Held != tt.wantHeld {
				t.Errorf("Held=%q, want %q", state.Held, tt.wantHeld)
			}
			if state.NotListed != tt.wantNotList {
				t.Errorf("NotListed=%v, want %v", state.NotListed, tt.wantNotList)
			}
		})
	}
}

func TestPositionItemIDsSkipsProviderWhenConfigured(t *testing.T) {
	tests := []struct {
		name       string
		listed     []string
		providerID string
		want       []string
	}{
		{name: "no provider keeps every item", listed: []string{"item-a", "item-b"}, want: []string{"item-a", "item-b"}},
		{name: "provider skipped among others", listed: []string{"item-a", "item-p", "item-b"}, providerID: "item-p", want: []string{"item-a", "item-b"}},
		{name: "provider skipped even when not listed", listed: []string{"item-a"}, providerID: "item-p", want: []string{"item-a"}},
		{name: "provider the only item leaves none", listed: []string{"item-p"}, providerID: "item-p", want: []string{}},
		{name: "empty list stays empty", providerID: "item-p", want: []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := providerTestService(tt.listed, tt.providerID).positionItemIDs()
			if len(got) == 0 && len(tt.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("positionItemIDs=%v, want %v", got, tt.want)
			}
		})
	}
}

func TestProviderNotListedWarningCodeOnly(t *testing.T) {
	if got := cashflowProviderNotListedWarnings(cashflowData{}); got != nil {
		t.Errorf("warning without the state: %v", got)
	}
	got := cashflowProviderNotListedWarnings(cashflowData{ProviderNotListed: true})
	if len(got) != 1 || got[0].Code != models.CashflowWarningProviderNotListed || got[0].Count != nil {
		t.Errorf("warning=%+v, want one code-only warning", got)
	}
}
