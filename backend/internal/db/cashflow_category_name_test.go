package db

import (
	"database/sql"
	"errors"
	"strings"
	"testing"
)

// Fake names only.
const fakeOwnerCategoryName = "Fake Café"

func openWithFakeOwnerCategory(t *testing.T) (*sql.DB, string) {
	t.Helper()
	database := openMigrated(t)
	tx, err := database.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := InsertNewCashflowOwnerCategory(tx, fakeOwnerCategoryName, "2026-01-01T00:00:00Z"); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return database, fakeOwnerCategoryName
}

func TestValidateNewCashflowCategoryName(t *testing.T) {
	database, _ := openWithFakeOwnerCategory(t)
	cases := []struct {
		name         string
		want         string
		wantInvalid  bool
		wantExisting string
	}{
		{name: "A", want: "A"},
		{name: "Fake Pets", want: "Fake Pets"},
		{name: "\t Fake Pets \n", want: "Fake Pets"},
		{name: "Fake Pets Club", want: "Fake Pets Club"},
		{name: strings.Repeat("x", 30), want: strings.Repeat("x", 30)},
		{name: " " + strings.Repeat("x", 30) + " ", want: strings.Repeat("x", 30)},

		{name: "", wantInvalid: true},
		{name: "   ", wantInvalid: true},
		{name: "\t\n", wantInvalid: true},
		{name: strings.Repeat("x", 31), wantInvalid: true},
		{name: "Uncategorized", wantInvalid: true},
		{name: "UNCATEGORIZED", wantInvalid: true},
		{name: " uncategorized ", wantInvalid: true},
		{name: "Uncatégorized", wantInvalid: true},

		{name: "Housing", wantExisting: "Housing"},
		{name: "HOUSING", wantExisting: "Housing"},
		{name: "Bank Fées", wantExisting: "Bank Fees"},
		{name: "fake café", wantExisting: fakeOwnerCategoryName},
		{name: "FAKE CAFE", wantExisting: fakeOwnerCategoryName},

		{name: "Ref 111.111.111-11", wantInvalid: true},
		{name: "00012345678901", wantInvalid: true},

		{name: "Fake\tPets", wantInvalid: true},
		{name: "Fake\nPets", wantInvalid: true},
		{name: "Fake\x00Pets", wantInvalid: true},
		{name: "Fake\x7fPets", wantInvalid: true},
		{name: "Fake\u200bPets", wantInvalid: true},
		{name: "Fake\xffPets", wantInvalid: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ValidateNewCashflowCategoryName(database, tc.name)
			if tc.wantInvalid {
				if !errors.Is(err, ErrInvalidCashflowCategoryName) {
					t.Fatalf("err = %v, want invalid", err)
				}
			} else if tc.wantExisting != "" {
				var taken *CashflowCategoryTakenError
				if !errors.As(err, &taken) {
					t.Fatalf("err = %v, want taken", err)
				}
				if taken.Existing != tc.wantExisting {
					t.Fatalf("Existing = %q, want %q", taken.Existing, tc.wantExisting)
				}
			} else {
				if err != nil {
					t.Fatalf("err = %v", err)
				}
				if got != tc.want {
					t.Fatalf("got %q, want %q", got, tc.want)
				}
			}
			if err != nil {
				if trimmed := strings.TrimSpace(tc.name); trimmed != "" && strings.Contains(err.Error(), trimmed) {
					t.Fatalf("error text %q contains the name", err.Error())
				}
			}
		})
	}
}

func TestValidateNewCashflowCategoryNameLengthAndSpacing(t *testing.T) {
	database := openMigrated(t)
	cases := []struct {
		name        string
		want        string
		wantInvalid bool
	}{
		{name: strings.Repeat("é", 30), want: strings.Repeat("é", 30)},
		{name: strings.Repeat("é", 31), wantInvalid: true},
		{name: "Fake\u00a0Pets", wantInvalid: true},
		{name: "Fake\u2028Pets", wantInvalid: true},
		{name: "Fake\u3000Pets", wantInvalid: true},
		{name: "\u00a0Fake Pets\u00a0", want: "Fake Pets"},
		{name: "Fake  Pets", wantInvalid: true},
		{name: "Fake   Pets", wantInvalid: true},
		{name: "Fake Pets", want: "Fake Pets"},
		{name: "\u0301", wantInvalid: true},
		{name: " \u0303\u0308 ", wantInvalid: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ValidateNewCashflowCategoryName(database, tc.name)
			if tc.wantInvalid {
				if !errors.Is(err, ErrInvalidCashflowCategoryName) {
					t.Fatalf("err = %v, want invalid", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestInsertNewCashflowOwnerCategoryStoresTrimmedName(t *testing.T) {
	database := openMigrated(t)
	tx, err := database.Begin()
	if err != nil {
		t.Fatal(err)
	}
	stored, err := InsertNewCashflowOwnerCategory(tx, "  Fake Pets  ", "2026-01-01T00:00:00Z")
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if stored != "Fake Pets" {
		t.Fatalf("stored = %q, want %q", stored, "Fake Pets")
	}
	if _, err := InsertNewCashflowOwnerCategory(tx, "fake pets", "2026-01-01T00:00:00Z"); !errors.As(err, new(*CashflowCategoryTakenError)) {
		_ = tx.Rollback()
		t.Fatalf("second insert err = %v, want taken", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	names, err := ListCashflowOwnerCategories(database)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 1 || names[0] != "Fake Pets" {
		t.Fatalf("owner categories = %v, want [Fake Pets]", names)
	}
}

func TestInsertNewCashflowOwnerCategoryRejectsWithoutWriting(t *testing.T) {
	database := openMigrated(t)
	tx, err := database.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := InsertNewCashflowOwnerCategory(tx, "Uncategorized", "2026-01-01T00:00:00Z"); !errors.Is(err, ErrInvalidCashflowCategoryName) {
		t.Fatalf("err = %v, want invalid", err)
	}
	names, err := ListCashflowOwnerCategories(tx)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 0 {
		t.Fatalf("owner categories = %v, want none", names)
	}
}

func TestCashflowCategoryKindsKeepsCaseVariantFromSeed(t *testing.T) {
	database, _ := openWithFakeOwnerCategory(t)
	if _, err := database.Exec(`INSERT INTO cashflow_categories(name, kind) VALUES('fake café', 'spending')`); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := database.QueryRow(`SELECT COUNT(*) FROM cashflow_category_kinds WHERE name IN (?, ?)`,
		"fake café", fakeOwnerCategoryName).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("entries = %d, want 2", count)
	}
}
