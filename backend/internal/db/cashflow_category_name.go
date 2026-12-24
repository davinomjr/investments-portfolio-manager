package db

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"investments-portfolio-manager/backend/internal/piimask"
	"investments-portfolio-manager/backend/internal/textfold"
)

// UncategorizedCategory is the label for rows no rule or override names. No owner category may take it.
const UncategorizedCategory = "Uncategorized"

const (
	cashflowCategoryNameMaxRunes = 30
	cashflowListCategoryNamesSQL = `SELECT name FROM cashflow_category_kinds ORDER BY name`
	cashflowListCategoryNamesErr = "list cashflow category names"
)

// ErrInvalidCashflowCategoryName is returned for a name that cannot be stored. Its text never includes the name.
var ErrInvalidCashflowCategoryName = errors.New("invalid category name")

// CashflowCategoryTakenError is returned when the name matches a stored category ignoring case and accents.
// Existing is that stored name, so the caller can offer it; Error never includes it.
type CashflowCategoryTakenError struct {
	Existing string
}

func (e *CashflowCategoryTakenError) Error() string {
	return "category already exists"
}

// checkCashflowCategoryName applies the rules that need no database. Only a single ASCII space may sit inside
// a name: other spaces and control or format characters would make two names look alike.
func checkCashflowCategoryName(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if !utf8.ValidString(trimmed) {
		return "", ErrInvalidCashflowCategoryName
	}
	if n := utf8.RuneCountInString(trimmed); n == 0 || n > cashflowCategoryNameMaxRunes {
		return "", ErrInvalidCashflowCategoryName
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || (unicode.IsSpace(r) && r != ' ') {
			return "", ErrInvalidCashflowCategoryName
		}
	}
	if strings.Contains(trimmed, "  ") {
		return "", ErrInvalidCashflowCategoryName
	}
	// A masked name would show something other than what was typed, and it must not carry tax IDs.
	if piimask.Description(trimmed) != trimmed {
		return "", ErrInvalidCashflowCategoryName
	}
	folded := textfold.Fold(trimmed)
	if folded == "" || folded == textfold.Fold(UncategorizedCategory) {
		return "", ErrInvalidCashflowCategoryName
	}
	return trimmed, nil
}

// ValidateNewCashflowCategoryName returns the trimmed name if it may be stored as a new owner category.
// Seed and owner names are compared folded, so a case or accent variant is taken. Run it on the same
// transaction that stores the name, or the check and the insert can interleave with another writer.
func ValidateNewCashflowCategoryName(q cashflowQuerier, name string) (string, error) {
	trimmed, err := checkCashflowCategoryName(name)
	if err != nil {
		return "", err
	}
	rows, err := q.Query(cashflowListCategoryNamesSQL)
	if err != nil {
		return "", fmt.Errorf("%s: %w", cashflowListCategoryNamesErr, err)
	}
	defer func() { _ = rows.Close() }()
	folded := textfold.Fold(trimmed)
	for rows.Next() {
		var stored string
		if err := rows.Scan(&stored); err != nil {
			return "", fmt.Errorf("%s: %w", cashflowListCategoryNamesErr, err)
		}
		if textfold.Fold(stored) == folded {
			return "", &CashflowCategoryTakenError{Existing: stored}
		}
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("%s: %w", cashflowListCategoryNamesErr, err)
	}
	return trimmed, nil
}

// InsertNewCashflowOwnerCategory validates the name and stores it in tx, so a failed save rolls back with
// the rest of it. It returns the stored name. createdAt is UTC RFC3339.
func InsertNewCashflowOwnerCategory(tx *sql.Tx, name, createdAt string) (string, error) {
	stored, err := ValidateNewCashflowCategoryName(tx, name)
	if err != nil {
		return "", err
	}
	if err := InsertCashflowOwnerCategory(tx, stored, createdAt); err != nil {
		return "", err
	}
	return stored, nil
}
