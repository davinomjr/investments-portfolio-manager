package main

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"slices"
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
	if err := config.CheckSessionSecret(cfg.AuthJWTSecret); err != nil {
		log.Fatalf("startup failed: %v", err)
	}
	cashflow, err := config.LoadCashflow()
	if err != nil {
		log.Fatalf("startup failed: %v", err)
	}
	cfg.Cashflow = cashflow
	mcpKey, err := config.LoadMCPKey()
	if err != nil {
		log.Print(err)
	}
	cfg.MCPKeySHA256 = mcpKey
	_ = os.MkdirAll(cfg.DataCacheDir, 0o755)

	database, err := db.OpenSQLite(cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("startup failed: open database: %v", err)
	}

	if err := db.Migrate(database); err != nil {
		log.Fatalf("startup failed: migrate: %v", err)
	}
	cashflowRuleFailure := startCashflowRules(database, cfg.Cashflow)
	if _, err := db.ResetHistoryOnSourceChange(database, cfg.Cashflow.SourceComplete(), cfg.Cashflow.SourceFingerprint()); err != nil {
		log.Fatalf("startup failed: cashflow history reset: %v", err)
	}
	providerListed := slices.Contains(cfg.PluggyItemIDs, cfg.Cashflow.ProviderItemID)
	if _, err := db.SyncProviderActivation(database, cfg.Cashflow.ProviderItemID, providerListed, time.Now().UTC().Format(time.RFC3339)); err != nil {
		log.Fatalf("startup failed: cashflow provider activation: %v", err)
	}

	// Railway stops the previous deployment with SIGTERM once a new one is
	// live. Exiting cleanly (status 0) keeps that from being reported as a
	// crash, and lets in-flight requests and the SQLite volume wind down.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	service := buildService(database, cfg, cashflowRuleFailure)
	service.WarmTesouroDireto()
	service.StartSyncScheduler(ctx)
	server := newServer(cfg.Addr, httpapi.New(service, cfg))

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
	cashflowRulesImportedLog  = "cashflow rules imported: %d"
	cashflowRulesImportFailed = "cashflow rules import failed: %v"
	cashflowRulesSkippedLog   = "cashflow rules skipped: %d"
	cashflowRulesCheckFailed  = "cashflow rules check failed: %v"
)

// Limits on how long a connection may take. Header and body limits count from the start of the request,
// so a sender that trickles bytes cannot extend them. The answer limit stays above the connector's 60-second call limit.
const (
	headerLimit  = 10 * time.Second
	requestLimit = 30 * time.Second
	answerLimit  = 120 * time.Second
	idleLimit    = 120 * time.Second
)

// newServer returns the backend's HTTP server with the connection limits above.
func newServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: headerLimit,
		ReadTimeout:       requestLimit,
		WriteTimeout:      answerLimit,
		IdleTimeout:       idleLimit,
	}
}

// buildService wires the service the handlers use, with the startup import failure for the banner.
func buildService(database *sql.DB, cfg config.Config, failure error) *services.Service {
	service := services.New(database, cfg)
	service.CashflowRuleFailure = failure
	return service
}

// startCashflowRules imports CASHFLOW_RULES into the database once. It never stops startup: the page reads
// the stored rules, so a failed import leaves the page without the variable's rules and returns the error to show.
func startCashflowRules(database *sql.DB, cfg config.CashflowConfig) error {
	imported, err := db.ImportCashflowRules(database, cfg.RulesRaw)
	switch {
	case err != nil:
		log.Printf(cashflowRulesImportFailed, err)
	case imported > 0:
		log.Printf(cashflowRulesImportedLog, imported)
	}
	if _, skipped, checkErr := db.LoadCashflowRules(context.Background(), database); checkErr != nil {
		log.Printf(cashflowRulesCheckFailed, checkErr)
	} else {
		log.Printf(cashflowRulesSkippedLog, len(skipped))
	}
	return err
}
