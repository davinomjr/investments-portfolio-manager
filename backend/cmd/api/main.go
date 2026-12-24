package main

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/httpapi"
	"investments-portfolio-manager/backend/internal/logging"
	"investments-portfolio-manager/backend/internal/services"
)

func main() {
	logging.Setup()
	cfg := config.Load()
	cashflow, err := config.LoadCashflow()
	if err != nil {
		log.Fatalf("startup failed: %v", err)
	}
	cfg.Cashflow = cashflow
	_ = os.MkdirAll(cfg.DataCacheDir, 0o755)

	database, err := db.OpenSQLite(cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("startup failed: open database: %v", err)
	}

	if err := db.Migrate(database); err != nil {
		log.Fatalf("startup failed: migrate: %v", err)
	}
	cashflowRules, cashflowRuleFailure := startCashflowRules(database, cfg.Cashflow)
	if _, err := db.ResetHistoryOnSourceChange(database, cfg.Cashflow.SourceComplete(), cfg.Cashflow.SourceFingerprint()); err != nil {
		log.Fatalf("startup failed: cashflow history reset: %v", err)
	}

	// Railway stops the previous deployment with SIGTERM once a new one is
	// live. Exiting cleanly (status 0) keeps that from being reported as a
	// crash, and lets in-flight requests and the SQLite volume wind down.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	service := buildService(database, cfg, cashflowRules, cashflowRuleFailure)
	service.WarmTesouroDireto()
	service.StartSyncScheduler(ctx)
	server := &http.Server{
		Addr:    cfg.Addr,
		Handler: httpapi.New(service, cfg),
	}

	serverErr := make(chan error, 1)
	go func() {
		log.Printf("backend listening on http://%s", cfg.Addr)
		serverErr <- server.ListenAndServe()
	}()

	select {
	case err := <-serverErr:
		if !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server failed: %v", err)
		}
	case <-ctx.Done():
		log.Printf("shutdown signal received, draining requests")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Printf("graceful shutdown incomplete: %v", err)
		}
	}
	if err := database.Close(); err != nil {
		log.Printf("database close: %v", err)
	}
	log.Printf("backend stopped")
}

// Startup log lines name the variable and rule index only. The logger reads "failed" as error.
const (
	cashflowRulesImportedLog    = "cashflow rules imported: %d"
	cashflowRulesImportFailed   = "cashflow rules import failed: %v"
	cashflowRulesApplyFailedLog = "cashflow rules failed to apply: %v"
)

// buildService wires the service the handlers use, with the startup rules and failure.
func buildService(database *sql.DB, cfg config.Config, rules []db.ResolvedCashflowRule, failure error) *services.Service {
	service := services.New(database, cfg)
	service.CashflowRules = rules
	service.CashflowRuleFailure = failure
	return service
}

// startCashflowRules imports CASHFLOW_RULES and resolves the variable rules the page applies. It never stops startup.
// A bad variable or a seed mismatch applies no variable rules; a failed import leaves them applied. The returned
// error is the first failure, for the service to show, and is nil when both steps worked.
func startCashflowRules(database *sql.DB, cfg config.CashflowConfig) ([]db.ResolvedCashflowRule, error) {
	imported, importErr := db.ImportCashflowRules(database, cfg.RulesRaw)
	switch {
	case importErr != nil:
		log.Printf(cashflowRulesImportFailed, importErr)
	case imported > 0:
		log.Printf(cashflowRulesImportedLog, imported)
	}

	var (
		rules []db.ResolvedCashflowRule
		err   error
	)
	if cfg.RulesErr != nil {
		err = db.VariableRuleFailure(cfg.RulesErr)
	} else {
		rules, err = db.ResolveCashflowRules(database, cfg.Rules)
	}
	if err != nil {
		rules = nil
		// The import already logged the same cause when it failed on this value.
		if importErr == nil || err.Error() != importErr.Error() {
			log.Printf(cashflowRulesApplyFailedLog, err)
		}
	}
	if importErr != nil {
		return rules, importErr
	}
	return rules, err
}
