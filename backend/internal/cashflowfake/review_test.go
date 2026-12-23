package cashflowfake

import (
	"context"
	"path/filepath"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/services"
)

const (
	reviewBucketSpending   = "spending"
	reviewBucketNotCounted = "not_counted_yet"
	reviewBucketMove       = "move"

	// Queue reasons as the services package spells them.
	reasonBankTransfers       = "bank_transfers"
	reasonUncategorized       = "uncategorized"
	reasonExchange            = "exchange"
	reasonOwnAccountElsewhere = "own_account_elsewhere"
	reviewSearchAmount        = "4.350,00"
	reviewPageSize            = 1
	reviewQueueMin            = 100
	reviewCardPaymentSub      = "card_payment"
	reviewBankFeesCategory    = "Bank Fees"
)

// reviewService builds the database, applies the review scenario and returns
// the services read path over it, as the API reads it.
func reviewService(t *testing.T) *services.Service {
	t.Helper()
	path := filepath.Join(t.TempDir(), testDBFile)
	res := testBuild(t, path, testToday())
	database, err := db.OpenSQLite(path)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	now, err := ParseToday(testToday())
	if err != nil {
		t.Fatalf("parse today: %v", err)
	}
	if err := Apply(context.Background(), database, ScenarioReview, now); err != nil {
		t.Fatalf("apply review: %v", err)
	}
	cashflow, err := config.LoadCashflowFrom(envGetter(res.Env))
	if err != nil {
		t.Fatalf("load cashflow env: %v", err)
	}
	cfg := config.Config{DefaultUserID: 1, PluggyItemIDs: buildConfig().PluggyItemIDs, Cashflow: cashflow}
	return services.New(database, cfg)
}

func TestReviewScenarioQueueCountsByReason(t *testing.T) {
	svc := reviewService(t)
	ctx := context.Background()

	for _, reason := range []string{reasonBankTransfers, reasonUncategorized, reasonExchange, reasonOwnAccountElsewhere} {
		page, err := svc.CashflowReview(ctx, reason, 1, reviewPageSize)
		if err != nil {
			t.Fatalf("review %s: %v", reason, err)
		}
		if page.Total == 0 {
			t.Fatalf("review %s total = 0, want more than 0", reason)
		}
	}
	all, err := svc.CashflowReview(ctx, "", 1, reviewPageSize)
	if err != nil {
		t.Fatalf("review all: %v", err)
	}
	if all.Total <= reviewQueueMin {
		t.Fatalf("review total = %d, want more than %d", all.Total, reviewQueueMin)
	}
}

func TestReviewScenarioNamedRows(t *testing.T) {
	svc := reviewService(t)
	ctx := context.Background()

	cases := []struct {
		name   string
		query  string
		id     string
		bucket string
		reason string
		sub    string
		hasOv  bool
	}{
		{name: "amount", query: reviewSearchAmount, id: reviewIDAmount, bucket: reviewBucketSpending, reason: reasonBankTransfers},
		{name: "uncategorized", query: reviewUncatLabel, id: reviewIDUncat, bucket: reviewBucketSpending, reason: reasonUncategorized},
		{name: "exchange", query: reviewExchangeLabel, id: reviewIDExchange, bucket: reviewBucketNotCounted, reason: reasonExchange},
		{name: "own elsewhere", query: reviewOwnLabel, id: reviewIDOwn, bucket: reviewBucketNotCounted, reason: reasonOwnAccountElsewhere},
		{name: "reviewed", query: reviewReviewedLabel, id: reviewIDReviewed, bucket: reviewBucketSpending, reason: reasonBankTransfers, hasOv: true},
		{name: "subscription", query: reviewSubMarker, id: reviewIDSub, bucket: reviewBucketSpending},
		{name: "bill bank debit", query: reviewBillMarker, id: reviewIDBill, bucket: reviewBucketSpending, reason: reasonBankTransfers},
		{name: "bill card credit", query: reviewBillMarker, id: reviewIDBillCard, bucket: reviewBucketMove, sub: reviewCardPaymentSub},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			page, err := svc.CashflowSearch(ctx, tt.query, 1, 500)
			if err != nil {
				t.Fatalf("search %q: %v", tt.query, err)
			}
			row, ok := findReviewRow(page, tt.id)
			if !ok {
				t.Fatalf("search %q: row %s not found among %d items", tt.query, tt.id, len(page.Items))
			}
			if row.Bucket != tt.bucket {
				t.Fatalf("bucket = %q, want %q", row.Bucket, tt.bucket)
			}
			if row.ReviewReason != tt.reason {
				t.Fatalf("review_reason = %q, want %q", row.ReviewReason, tt.reason)
			}
			if tt.sub != "" && row.Sub != tt.sub {
				t.Fatalf("sub = %q, want %q", row.Sub, tt.sub)
			}
			if tt.hasOv != (row.Override != nil) {
				t.Fatalf("override present = %v, want %v", row.Override != nil, tt.hasOv)
			}
		})
	}
}

func TestReviewScenarioSpecialRows(t *testing.T) {
	svc := reviewService(t)
	ctx := context.Background()

	page, err := svc.CashflowSearch(ctx, reviewSearchAmount, 1, 500)
	if err != nil {
		t.Fatalf("search amount: %v", err)
	}
	if _, ok := findReviewRow(page, reviewIDAmount); !ok {
		t.Fatalf("amount search %q did not find %s", reviewSearchAmount, reviewIDAmount)
	}

	sub, err := svc.CashflowSearch(ctx, reviewSubMarker, 1, 500)
	if err != nil {
		t.Fatalf("search subscription: %v", err)
	}
	row, ok := findReviewRow(sub, reviewIDSub)
	if !ok {
		t.Fatalf("subscription row %s not found", reviewIDSub)
	}
	if row.AccountType != accountCredit || row.Category != reviewBankFeesCategory {
		t.Fatalf("subscription account_type = %q category = %q, want %q and %q", row.AccountType, row.Category, accountCredit, reviewBankFeesCategory)
	}
}

// findReviewRow returns the search or transaction item with the given id.
func findReviewRow(page models.CashflowTransactionsPage, id string) (models.CashflowTransaction, bool) {
	for _, item := range page.Items {
		if item.ID == id {
			return item, true
		}
	}
	return models.CashflowTransaction{}, false
}
