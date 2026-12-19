package httpapi

import (
	"fmt"
	"strings"
	"testing"
)

// Edge cases for GET /transactions (PR 16 review). Fake data only.

// A huge page number must not wrap the offset and return page 1's rows: the
// page is past the end, so items is [] and total is the real count.
func TestTransactionsEndpointHugePageReturnsEmptyPage(t *testing.T) {
	database := newTestDB(t)
	seedAccount(t, database, accountSeed{ID: "acc-a1", ItemID: "item-aaaa", Type: "BANK", Subtype: "CHECKING_ACCOUNT"})
	for i := 1; i <= 3; i++ {
		seedTransaction(t, database, txSeed{ID: fmt.Sprintf("tx-%02d", i), AccountID: "acc-a1", Date: fmt.Sprintf("2026-12-%02d", i)})
	}
	h := newTransactionsHandler(database, "item-aaaa")

	base := transactionsPage(t, getTransactions(t, h, "?page_size=500", true))
	if base.Total != 3 || len(base.Items) != 3 {
		t.Fatalf("baseline total/items = %d/%d, want 3/3", base.Total, len(base.Items))
	}

	for _, query := range []string{
		"?page=9223372036854775807&page_size=500",
		"?page=99999999999999999999999&page_size=500",
		"?page=9223372036854775807",
	} {
		t.Run(query, func(t *testing.T) {
			rec := getTransactions(t, h, query, true)
			raw := rec.Body.String() // read before transactionsPage consumes the buffer
			body := transactionsPage(t, rec)
			if !strings.Contains(raw, `"items":[]`) {
				t.Fatalf("items is not []: %s", raw)
			}
			if len(body.Items) != 0 {
				t.Fatalf("items = %v, want none (page past the end)", transactionIDs(body.Items))
			}
			if body.Total != base.Total {
				t.Fatalf("total = %d, want %d", body.Total, base.Total)
			}
		})
	}
}

// An override stored as ” is absent: the effective category is the Pluggy
// category, the override field is null, and a real override still wins.
func TestTransactionsEndpointEmptyOverrideIsAbsent(t *testing.T) {
	database := newTestDB(t)
	seedAccount(t, database, accountSeed{ID: "acc-a1", ItemID: "item-aaaa", Type: "BANK", Subtype: "CHECKING_ACCOUNT"})
	seedTransaction(t, database, txSeed{ID: "tx-empty", AccountID: "acc-a1", Date: "2026-12-11", PluggyCategory: "Food"})
	seedTransactionOverride(t, database, "tx-empty", "")
	seedTransaction(t, database, txSeed{ID: "tx-travel", AccountID: "acc-a1", Date: "2026-12-10", PluggyCategory: "Food"})
	seedTransactionOverride(t, database, "tx-travel", "Travel")
	h := newTransactionsHandler(database, "item-aaaa")

	food := transactionsPage(t, getTransactions(t, h, "?category=Food", true))
	assertTransactionIDs(t, "category=Food", food.Items, []string{"tx-empty"})

	travel := transactionsPage(t, getTransactions(t, h, "?category=Travel", true))
	assertTransactionIDs(t, "category=Travel", travel.Items, []string{"tx-travel"})

	all := transactionsPage(t, getTransactions(t, h, "", true))
	byID := map[string]map[string]any{}
	for _, item := range all.Items {
		byID[item["id"].(string)] = item
	}
	empty := byID["tx-empty"]
	if empty["category"] != "Food" || empty["override"] != nil || empty["pluggy_category"] != "Food" {
		t.Errorf("tx-empty category/override/pluggy_category = %v/%v/%v, want Food/null/Food",
			empty["category"], empty["override"], empty["pluggy_category"])
	}
	travelItem := byID["tx-travel"]
	if travelItem["category"] != "Travel" || travelItem["override"] != "Travel" {
		t.Errorf("tx-travel category/override = %v/%v, want Travel/Travel", travelItem["category"], travelItem["override"])
	}
}
