package services

import (
	"context"
	"reflect"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
)

// switchCoverage is each month's coverage as the summary reports it.
type switchCoverage struct {
	Month                            string
	Full                             bool
	AccountsCovered, AccountsInScope int
}

func switchCoverageOf(t *testing.T, env *accountsJobEnv) []switchCoverage {
	t.Helper()
	sum, err := env.svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("summary: %v", err)
	}
	out := make([]switchCoverage, 0, len(sum.Months))
	for _, m := range sum.Months {
		out = append(out, switchCoverage{Month: m.Month, Full: m.Full, AccountsCovered: m.AccountsCovered, AccountsInScope: m.AccountsInScope})
	}
	return out
}

// Provider history older and newer than the bank's, read from the database through the summary: the provider
// account is flagged, so it never decides a month. The months must equal those with the provider item absent.
func TestProviderAccountFlagKeepsMonthCoverageFromDatabase(t *testing.T) {
	cbDown := false
	env := readyJobEnv(t, true, &cbDown)
	env.seedTx("fake-tx-provider-old", readyJobDollarAcc, "2026-10-01", txStatusPosted, "2026-12-24T00:00:00Z", 0)
	env.runJob()
	if readyJobGateStamp(t, env) == "" {
		t.Fatalf("gate not open; the coverage check needs the provider item read")
	}
	env.svc.providerActiveItem = readyJobProvider
	read := switchCoverageOf(t, env)

	env.svc.providerActiveItem = ""
	saved := env.svc.Config.Cashflow
	env.svc.Config.Cashflow = config.CashflowConfig{}
	defer func() { env.svc.Config.Cashflow = saved }()
	if want := switchCoverageOf(t, env); !reflect.DeepEqual(read, want) {
		t.Errorf("month coverage with the provider item read = %+v, want %+v without it", read, want)
	}
}
