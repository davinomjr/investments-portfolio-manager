package main

import (
	"context"
	"path/filepath"
	"testing"

	"investments-portfolio-manager/backend/internal/cashflowfake"
	"investments-portfolio-manager/backend/internal/db"
)

const (
	testFixedDay  = "2026-11-10"
	testDueNowID  = "fake-tx-due-now"
	testDueNowDay = "2026-11-30"
	testDateSQL   = `SELECT date FROM transactions WHERE id = ?`
)

func TestApplyScenarioUsesGivenDay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fake.db")
	day, err := cashflowfake.ParseToday(testFixedDay)
	if err != nil {
		t.Fatalf("parse today: %v", err)
	}
	if _, err := cashflowfake.Build(context.Background(), cashflowfake.Options{DBPath: path, Today: day}); err != nil {
		t.Fatalf("build: %v", err)
	}
	if err := applyScenario(path, cashflowfake.ScenarioDueNow, day); err != nil {
		t.Fatalf("apply due-now: %v", err)
	}

	database, err := db.OpenSQLite(path)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()
	var date string
	if err := database.QueryRow(testDateSQL, testDueNowID).Scan(&date); err != nil {
		t.Fatalf("read due-now date: %v", err)
	}
	if date != testDueNowDay {
		t.Fatalf("due-now date = %s, want %s (the last day of the given day's month)", date, testDueNowDay)
	}
}
