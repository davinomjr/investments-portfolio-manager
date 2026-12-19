package services

import (
	"reflect"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
)

// TestSchedulerSourceOrder pins the full source order: Pluggy, then the
// Pluggy accounts source, then IBKR.
func TestSchedulerSourceOrder(t *testing.T) {
	svc := newTestServiceWithConfig(t, config.Config{DefaultUserID: 1})
	sch := svc.newSyncScheduler([]int{480})
	got := make([]string, 0, len(sch.sources))
	for _, src := range sch.sources {
		got = append(got, src.name)
	}
	want := []string{"pluggy", "pluggy_accounts", "ibkr"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("source order = %v, want %v", got, want)
	}
}
