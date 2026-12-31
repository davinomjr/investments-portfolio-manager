package models

import "time"

// SyncOutcome is how the newest finished run of a sync ended; empty when none finished.
type SyncOutcome string

const (
	SyncCompleted SyncOutcome = "completed"
	SyncFailed    SyncOutcome = "failed"
)

// SyncState is how fresh the data of one investment sync is.
type SyncState struct {
	// Both times belong to the newest completed run, and are nil when none completed.
	LastStartedAt   *time.Time
	LastCompletedAt *time.Time
	LastOutcome     SyncOutcome
	Stale           bool
	DataStopsAt     *string // Brazil calendar day, 2006-01-02
}

// InvestmentSyncs is the state of the syncs that bring positions.
type InvestmentSyncs struct {
	Pluggy SyncState
	// IBKR is nil when it is neither configured nor has positions.
	IBKR *SyncState
	// LotsMayBeOutdated means the newest completed Pluggy sync left no lot of its own.
	LotsMayBeOutdated bool
}
