// Command cashflowfake builds a SQLite database of fake cash flow data for
// a local API run. It prints the environment settings that point the API at it.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"investments-portfolio-manager/backend/internal/cashflowfake"
	"investments-portfolio-manager/backend/internal/db"
)

const (
	usageDB       = "path of the new SQLite file (must not exist)"
	usageToday    = "generate data up to this day, YYYY-MM-DD (default: today); the API reads the real clock, so other days give numbers it will not reproduce"
	usageScenario = "sync state or data scenario to apply after the build: healthy, failed, running, stale, unhealthy, item-only, partial-accounts, due-now, review, rules, invested, provider-off, provider-not-ready, provider-ready, provider-missing-rate, provider-warned, investments"
	usageNoRes    = "print no reserve setting, so the API reports the reserve as not configured"
	usageNoLiq    = "print no liquidity tickers, so the API reports liquidity as not configured"
	errUsage      = "cashflowfake: -db is required"
	errToday      = "cashflowfake: -today must be YYYY-MM-DD"
	errBuild      = "cashflowfake: build failed"
)

func main() {
	dbPath := flag.String("db", "", usageDB)
	todayFlag := flag.String("today", "", usageToday)
	scenarioFlag := flag.String("scenario", string(cashflowfake.ScenarioHealthy), usageScenario)
	noReserve := flag.Bool("no-reserve", false, usageNoRes)
	noLiquidity := flag.Bool("no-liquidity", false, usageNoLiq)
	flag.Parse()

	if *dbPath == "" {
		fmt.Fprintln(os.Stderr, errUsage)
		os.Exit(2)
	}
	today, err := cashflowfake.ParseToday(*todayFlag)
	if err != nil {
		fmt.Fprintln(os.Stderr, errToday)
		os.Exit(2)
	}
	scenario, err := cashflowfake.ParseScenario(*scenarioFlag)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	res, err := cashflowfake.Build(context.Background(), cashflowfake.Options{DBPath: *dbPath, Today: today})
	if err != nil {
		fmt.Fprintln(os.Stderr, errBuild)
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := applyScenario(res.DBPath, scenario, today); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("database:", res.DBPath)
	env := cashflowfake.EnvFor(res, scenario, *noReserve, *noLiquidity)
	for _, e := range env {
		fmt.Printf("%s=%s\n", e.Name, e.Value)
	}
}

func applyScenario(path string, scenario cashflowfake.Scenario, today time.Time) error {
	database, err := db.OpenSQLite(path)
	if err != nil {
		return err
	}
	defer func() { _ = database.Close() }()
	return cashflowfake.Apply(context.Background(), database, scenario, today)
}
