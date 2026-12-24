package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"investments-portfolio-manager/backend/internal/models"
)

// ErrPluggyAccountsRunning is returned by ImportPluggyAccounts while the
// latest pluggy_accounts job is running and younger than
// pluggyAccountsJobTimeout. The handler answers 409 with this text.
var ErrPluggyAccountsRunning = errors.New("Pluggy accounts sync is already running")

// pluggyAccountsSource is the import_jobs source of accounts sync rows.
const pluggyAccountsSource = "pluggy_accounts"

// pluggyAccountsJobTimeout bounds one accounts job run and is the age after
// which a "running" row is stale (its process is gone) and no longer blocks
// a new run. It matches the scheduler source's timeout.
const pluggyAccountsJobTimeout = 5 * time.Minute

// Fixed texts for the accounts job detail. The detail is shown in the
// dashboard badge, so it never carries a response body, a document, an
// account or bank name, a URL or a raw error text.
const (
	pluggyAccountsJobNotConfigured  = "Pluggy is not configured"
	pluggyAccountsJobAuthFailed     = "Pluggy auth failed"
	pluggyAccountsJobOwnUnavailable = "own documents unavailable"
	pluggyAccountsJobRatesFailed    = "exchange rates not updated"
	pluggyAccountsJobReadyFailed    = "provider readiness not recorded"
)

// pluggyAccountsJobTotals accumulates the counts reported in the job detail.
// Transaction and bill counts come only from accounts whose sync succeeded
// (a failed account contributes nothing), so they describe what the job
// reports as synced.
type pluggyAccountsJobTotals struct {
	accounts            int
	transactions        int
	pendingRemoved      int
	bills               int
	skippedAccounts     int
	skippedTransactions int
	skippedBills        int
}

// pluggyIDSuffix names an id in job details by its last 4 characters, for
// example "...ab12". The suffix passes through sanitizePluggyItemCode, so
// it is never more than 4 safe characters.
func pluggyIDSuffix(id string) string {
	runes := []rune(id)
	if len(runes) > 4 {
		runes = runes[len(runes)-4:]
	}
	return "..." + sanitizePluggyItemCode(string(runes))
}

// pluggyItemUnit names a Pluggy item in job details: "item ...ab12".
func pluggyItemUnit(itemID string) string {
	return "item " + pluggyIDSuffix(itemID)
}

// pluggyItemHealthUnit names an item whose health check failed: the item
// unit plus the health check's own HealthError. That error contains the
// endpoint (GET /items/{id}), so the item id in it is replaced by the
// suffix; the rest (endpoint, status code or fixed cause) is kept.
func pluggyItemHealthUnit(itemID, healthError string) string {
	scrubbed := strings.Replace(healthError, "/items/"+url.PathEscape(itemID), "/items/"+pluggyIDSuffix(itemID), 1)
	return pluggyItemUnit(itemID) + ": " + scrubbed
}

// pluggyAccountUnit names an account in job details: "<type>/<subtype>
// ...ab12", or "<type> ...ab12" when Pluggy sends no subtype. The type and
// subtype are sanitized codes and the id is named by its suffix. The
// account name and marketing name are never used here.
func pluggyAccountUnit(acc pluggyAccountRef) string {
	label := sanitizePluggyItemCode(acc.Type)
	if label == "" {
		label = "UNKNOWN"
	}
	if subtype := sanitizePluggyItemCode(acc.Subtype); subtype != "" {
		label += "/" + subtype
	}
	return label + " " + pluggyIDSuffix(acc.ID)
}

// runPluggyAccountsJob syncs every configured item and records the outcome on jobID.
// Any failed unit fails the job, but healthy units are still written; the returned error lets the scheduler retry.
// The outcome uses context.WithoutCancel, so a cancel never leaves the job "running".
// It is the body of the pluggy_accounts scheduler source and of the POST trigger, which creates the job row.
// The trigger's 409 window is 5 minutes since that row was created, not a liveness check: the context timeout cuts a run off at the same 5 minutes.
func (s *Service) runPluggyAccountsJob(ctx context.Context, jobID int64) error {
	writeCtx := context.WithoutCancel(ctx)
	finish := func(status, detail string) error {
		if _, err := s.updateJob(writeCtx, jobID, status, detail); err != nil {
			log.Printf("pluggy accounts job %d: recording the outcome failed", jobID)
		}
		if status == "completed" {
			return nil
		}
		return errors.New(detail)
	}

	if err := s.pluggyConfigured(); err != nil {
		return finish("failed", pluggyAccountsJobNotConfigured)
	}
	client := &http.Client{Timeout: 30 * time.Second}
	apiKey, err := s.pluggyAPIKey(ctx, client)
	if err != nil {
		// pluggyAPIKey's error carries a response body excerpt: it is
		// neither recorded nor logged.
		return finish("failed", pluggyAccountsJobAuthFailed)
	}
	// One run stamp for the whole job: every row this run writes carries it
	// as synced_at.
	runAt := s.pluggyRunStamp()

	var totals pluggyAccountsJobTotals
	var failed []string

	type healthyItem struct {
		itemID   string
		accounts pluggyItemAccountsResult
	}
	healthy := make([]healthyItem, 0, len(s.Config.PluggyItemIDs))

	// Phase 1: items and their accounts.
	seenItems := make(map[string]struct{}, len(s.Config.PluggyItemIDs))
	for _, itemID := range s.Config.PluggyItemIDs {
		// A repeated id in the configured list is synced once.
		if _, dup := seenItems[itemID]; dup {
			continue
		}
		seenItems[itemID] = struct{}{}
		health, err := s.checkPluggyItemHealth(ctx, client, apiKey, itemID)
		if err != nil {
			log.Printf("pluggy accounts: %s health check error", pluggyItemUnit(itemID))
			failed = append(failed, pluggyItemUnit(itemID)+": health check error")
			continue
		}
		if !health.Healthy {
			failed = append(failed, pluggyItemHealthUnit(itemID, health.HealthError))
			continue
		}
		res, err := s.syncPluggyAccountsForItemDetailed(ctx, client, apiKey, itemID, runAt)
		if err != nil {
			log.Printf("pluggy accounts: %s accounts: %v", pluggyItemUnit(itemID), err)
			failed = append(failed, pluggyItemUnit(itemID)+" accounts")
			continue
		}
		totals.accounts += len(res.Accounts)
		totals.skippedAccounts += res.SkippedNoID
		healthy = append(healthy, healthyItem{itemID: itemID, accounts: res})
	}

	// Own documents: the union over the healthy items' bank accounts. Only
	// when that is empty is /identity tried, for each healthy item.
	// An item with a foreign account contributes no documents, to this set or to /identity.
	var ownItems []healthyItem
	// The configured provider item is out whether it is held or ready: it is listed (healthy) and has a dollar account.
	providerID := s.Config.Cashflow.ProviderItemID
	for _, h := range healthy {
		if !h.accounts.ForeignAccount && h.itemID != providerID {
			ownItems = append(ownItems, h)
		}
	}
	own := make(map[string]struct{})
	for _, h := range ownItems {
		for digits := range h.accounts.OwnDocs {
			own[digits] = struct{}{}
		}
	}
	if len(own) == 0 {
		for _, h := range ownItems {
			docs, err := s.pluggyIdentityOwnDocuments(ctx, client, apiKey, h.itemID)
			if err != nil {
				// A /identity failure alone is not a failed unit.
				log.Printf("pluggy accounts: %s identity: %v", pluggyItemUnit(h.itemID), err)
				continue
			}
			for digits := range docs {
				own[digits] = struct{}{}
			}
		}
	}
	// Reported only when a healthy item was there to ask: with none healthy
	// there is no own set to be missing.
	ownUnavailable := len(ownItems) > 0 && len(own) == 0

	// Phase 2: transactions, then bills for CREDIT accounts, per account.
	for _, h := range healthy {
		for _, acc := range h.accounts.Accounts {
			unit := pluggyAccountUnit(acc)
			tx, err := s.syncPluggyAccountTransactions(ctx, client, apiKey, acc.ID, own, runAt)
			if err != nil {
				log.Printf("pluggy accounts: %s transactions: %v", unit, err)
				failed = append(failed, unit+" transactions")
			} else {
				totals.transactions += tx.Processed
				totals.pendingRemoved += tx.Deleted
				totals.skippedTransactions += tx.SkippedNoID
			}
			if !strings.EqualFold(acc.Type, "CREDIT") {
				continue
			}
			bills, err := s.syncPluggyBillsForAccount(ctx, client, apiKey, acc.ID, runAt)
			if err != nil {
				log.Printf("pluggy accounts: %s bills: %v", unit, err)
				failed = append(failed, unit+" bills")
				continue
			}
			totals.bills += bills.Stored
			totals.skippedBills += bills.SkippedNoID
		}
	}

	// Rates run after the accounts sync, even when an item failed. Their failure
	// is reported in the detail only; the job's status is decided by the units above.
	// A cancelled run starts no rate request: it has no time left for one.
	ratesFailed := false
	if ctx.Err() == nil {
		if err := s.refreshDollarRates(ctx); err != nil {
			log.Printf("pluggy accounts: exchange rates not updated")
			ratesFailed = true
		}
	}
	// The ready gate reads the rates just fetched, so it runs after them and, like them, also when an item failed.
	readyFailed := false
	if ctx.Err() == nil {
		if err := s.recordProviderReady(ctx, runAt); err != nil {
			log.Printf("pluggy accounts: provider readiness not recorded")
			readyFailed = true
		}
	}

	parts := []string{fmt.Sprintf("Synced %d accounts, %d transactions (%d pending removed), %d bills",
		totals.accounts, totals.transactions, totals.pendingRemoved, totals.bills)}
	if totals.skippedAccounts+totals.skippedTransactions+totals.skippedBills > 0 {
		parts = append(parts, fmt.Sprintf("skipped without id: accounts %d, transactions %d, bills %d",
			totals.skippedAccounts, totals.skippedTransactions, totals.skippedBills))
	}
	if ownUnavailable {
		parts = append(parts, pluggyAccountsJobOwnUnavailable)
	}
	if ratesFailed {
		parts = append(parts, pluggyAccountsJobRatesFailed)
	}
	if readyFailed {
		parts = append(parts, pluggyAccountsJobReadyFailed)
	}
	if len(failed) > 0 {
		parts = append(parts, "failed: "+strings.Join(failed, "; "))
		return finish("failed", strings.Join(parts, "; "))
	}
	return finish("completed", strings.Join(parts, "; "))
}

// ImportPluggyAccounts starts a Pluggy accounts sync in the background and
// returns its new job row (the handler answers 202). It returns a
// not-configured error when Pluggy is not set up, and
// ErrPluggyAccountsRunning while the latest pluggy_accounts job is running
// and fresh. A stale running row (older than pluggyAccountsJobTimeout) does
// not block: it starts a new run.
func (s *Service) ImportPluggyAccounts(ctx context.Context) (models.ImportJobResponse, error) {
	if err := s.pluggyConfigured(); err != nil {
		return models.ImportJobResponse{}, err
	}
	jobID, job, err := s.startPluggyAccountsJob(ctx)
	if err != nil {
		return models.ImportJobResponse{}, err
	}
	go func() {
		bgCtx, cancel := context.WithTimeout(context.Background(), pluggyAccountsJobTimeout)
		defer cancel()
		_ = s.runPluggyAccountsJob(bgCtx, jobID)
	}()
	return job, nil
}

// startPluggyAccountsJob checks for a fresh running job and creates the new
// row under jobStartMu, so the trigger and the scheduler cannot both create one.
func (s *Service) startPluggyAccountsJob(ctx context.Context) (int64, models.ImportJobResponse, error) {
	s.jobStartMu.Lock()
	defer s.jobStartMu.Unlock()
	running, err := s.pluggyAccountsRunning(ctx)
	if err != nil {
		return 0, models.ImportJobResponse{}, err
	}
	if running {
		return 0, models.ImportJobResponse{}, ErrPluggyAccountsRunning
	}
	return s.createJob(ctx, pluggyAccountsSource, "running", "Pluggy accounts sync started")
}

// pluggyAccountsRunning reports whether the latest pluggy_accounts job is
// "running" and was updated less than pluggyAccountsJobTimeout ago, by the
// injectable clock. An unparseable timestamp counts as not running, as in
// the scheduler.
func (s *Service) pluggyAccountsRunning(ctx context.Context) (bool, error) {
	job, err := s.GetLatestImportJob(ctx, []string{pluggyAccountsSource})
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if job.Status != "running" {
		return false, nil
	}
	updated, err := time.Parse(time.RFC3339, job.UpdatedAt)
	if err != nil {
		return false, nil
	}
	return s.pluggyNow().Sub(updated) < pluggyAccountsJobTimeout, nil
}
