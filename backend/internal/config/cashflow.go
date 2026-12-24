package config

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// CashflowConfig holds the cash flow classification inputs. Absent variables leave their field nil or empty.
type CashflowConfig struct {
	SalaryISPBs        []string
	ProviderCompanyIDs []string
	ProviderISPBs      []string
	MarketplaceISPBs   []string
	ConnectedISPBs     []string
	LiquidityTickers   []string
	LiquidityMarkers   []string
	// ReserveCents is nil when CASHFLOW_RESERVE_BRL is absent.
	ReserveCents *int64
	// Rules is nil when CASHFLOW_RULES is absent or invalid. RulesRaw is the value as set, and RulesErr says why it did not parse.
	Rules    []CashflowRule
	RulesRaw string
	RulesErr error
	// The provider account variables are all set or all absent; ProviderItemID is empty when they are absent.
	// They are not part of SourceFingerprint, so setting them never resets history.
	ProviderItemID        string
	ProviderRSUMarkers    []string
	ProviderBrokerMarkers []string
}

// reserveDecimal allows at most two decimals: a thousands-separated value such as 50.000 would otherwise read as R$50.00.
var reserveDecimal = regexp.MustCompile(`^(\d+(\.\d{1,2})?|\.\d{1,2})$`)

func LoadCashflow() (CashflowConfig, error) {
	return LoadCashflowFrom(os.Getenv)
}

// LoadCashflowFrom reads the cash flow variables through getenv. Errors name the variable but never echo its value.
func LoadCashflowFrom(getenv func(string) string) (CashflowConfig, error) {
	var (
		cfg CashflowConfig
		err error
	)
	if cfg.SalaryISPBs, err = loadDigitList(getenv, "CASHFLOW_SALARY_ISPBS", 8, ""); err != nil {
		return CashflowConfig{}, err
	}
	if cfg.ProviderCompanyIDs, err = loadDigitList(getenv, "CASHFLOW_PROVIDER_COMPANY_IDS", 14, "./-"); err != nil {
		return CashflowConfig{}, err
	}
	if cfg.ProviderISPBs, err = loadDigitList(getenv, "CASHFLOW_PROVIDER_ISPBS", 8, ""); err != nil {
		return CashflowConfig{}, err
	}
	if cfg.MarketplaceISPBs, err = loadDigitList(getenv, "CASHFLOW_MARKETPLACE_ISPBS", 8, ""); err != nil {
		return CashflowConfig{}, err
	}
	if cfg.ConnectedISPBs, err = loadDigitList(getenv, "CASHFLOW_CONNECTED_ISPBS", 8, ""); err != nil {
		return CashflowConfig{}, err
	}
	cfg.LiquidityTickers = splitList(getenv("CASHFLOW_LIQUIDITY_TICKERS"))
	cfg.LiquidityMarkers = splitList(getenv("CASHFLOW_LIQUIDITY_MARKERS"))
	if cfg.ReserveCents, err = loadReserveCents(getenv); err != nil {
		return CashflowConfig{}, err
	}
	if cfg.ProviderItemID, cfg.ProviderRSUMarkers, cfg.ProviderBrokerMarkers, err = loadProviderAccount(getenv); err != nil {
		return CashflowConfig{}, err
	}
	// A bad rules value does not fail the load: startup imports it, logs the failure and applies no variable rules.
	cfg.RulesRaw = getenv(CashflowRulesEnv)
	cfg.Rules, cfg.RulesErr = loadCashflowRules(getenv)
	return cfg, nil
}

// SourceComplete reports whether the inputs needed to classify a cash flow source are all configured.
func (c CashflowConfig) SourceComplete() bool {
	return len(c.SalaryISPBs) > 0 && len(c.ProviderCompanyIDs) > 0 && len(c.ProviderISPBs) > 0
}

func splitList(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if v := strings.TrimSpace(part); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// loadDigitList requires every entry to be exactly width digits once the characters in strip are removed.
func loadDigitList(getenv func(string) string, name string, width int, strip string) ([]string, error) {
	var out []string
	for _, entry := range splitList(getenv(name)) {
		if strip != "" {
			entry = strings.Map(func(r rune) rune {
				if strings.ContainsRune(strip, r) {
					return -1
				}
				return r
			}, entry)
		}
		if !isDigits(entry, width) {
			return nil, fmt.Errorf("invalid %s", name)
		}
		out = append(out, entry)
	}
	return out, nil
}

func isDigits(s string, width int) bool {
	if len(s) != width {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// loadProviderAccount requires the three provider variables to be set together or not at all. The error
// names the first variable that is missing and never a value.
func loadProviderAccount(getenv func(string) string) (string, []string, []string, error) {
	const (
		idName     = "CASHFLOW_PROVIDER_ITEM_ID"
		rsuName    = "CASHFLOW_PROVIDER_RSU_MARKERS"
		brokerName = "CASHFLOW_PROVIDER_BROKER_MARKERS"
	)
	item := strings.TrimSpace(getenv(idName))
	rsu := splitList(getenv(rsuName))
	broker := splitList(getenv(brokerName))
	set := []bool{item != "", len(rsu) > 0, len(broker) > 0}
	names := []string{idName, rsuName, brokerName}
	count := 0
	for _, on := range set {
		if on {
			count++
		}
	}
	switch count {
	case 0:
		return "", nil, nil, nil
	case len(set):
		return item, rsu, broker, nil
	}
	for i, on := range set {
		if !on {
			return "", nil, nil, fmt.Errorf("%s must be set with the other CASHFLOW_PROVIDER_* variables", names[i])
		}
	}
	return "", nil, nil, nil
}

func loadReserveCents(getenv func(string) string) (*int64, error) {
	const name = "CASHFLOW_RESERVE_BRL"
	raw := strings.TrimSpace(getenv(name))
	if raw == "" {
		return nil, nil
	}
	if !reserveDecimal.MatchString(raw) {
		return nil, fmt.Errorf("invalid %s", name)
	}
	whole, frac, _ := strings.Cut(raw, ".")
	frac = (frac + "00")[:2]
	cents, err := strconv.ParseInt(whole+frac, 10, 64)
	if err != nil || cents <= 0 {
		return nil, fmt.Errorf("invalid %s", name)
	}
	return &cents, nil
}
