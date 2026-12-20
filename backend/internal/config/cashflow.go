package config

import (
	"fmt"
	"math/big"
	"os"
	"regexp"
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
}

// reserveDecimal accepts plain dot-decimal numbers only, so NaN, Inf, signs and exponents are rejected.
var reserveDecimal = regexp.MustCompile(`^(\d+\.?\d*|\.\d+)$`)

// LoadCashflow reads the cash flow variables from the process environment.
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
	return cfg, nil
}

// SourceComplete reports whether the inputs needed to classify a cash flow source are all configured.
func (c CashflowConfig) SourceComplete() bool {
	return len(c.SalaryISPBs) > 0 && len(c.ProviderCompanyIDs) > 0 && len(c.ProviderISPBs) > 0
}

// splitList splits a comma-separated value, trims each entry and drops empty ones, keeping order.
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

// loadReserveCents parses the reserve exactly and rounds half up to centavos, so 12.345 becomes 1235.
func loadReserveCents(getenv func(string) string) (*int64, error) {
	const name = "CASHFLOW_RESERVE_BRL"
	raw := strings.TrimSpace(getenv(name))
	if raw == "" {
		return nil, nil
	}
	if !reserveDecimal.MatchString(raw) {
		return nil, fmt.Errorf("invalid %s", name)
	}
	value, ok := new(big.Rat).SetString(raw)
	if !ok || value.Sign() <= 0 {
		return nil, fmt.Errorf("invalid %s", name)
	}
	// floor(value*100 + 1/2) for a positive rational, computed without floats.
	scaled := new(big.Rat).Mul(value, big.NewRat(100, 1))
	num := new(big.Int).Mul(scaled.Num(), big.NewInt(2))
	num.Add(num, scaled.Denom())
	den := new(big.Int).Mul(scaled.Denom(), big.NewInt(2))
	cents := num.Quo(num, den)
	if !cents.IsInt64() || cents.Sign() == 0 {
		return nil, fmt.Errorf("invalid %s", name)
	}
	v := cents.Int64()
	return &v, nil
}
