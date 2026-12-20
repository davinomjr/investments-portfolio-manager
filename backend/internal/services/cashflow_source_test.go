package services

import (
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
)

const (
	testOwnCPF   = "111.111.111-11"
	testOtherCPF = "222.222.222-22"
)

var (
	testOwnSet        = map[string]struct{}{"11111111111": {}}
	testSalaryISPB    = fakeISPBs[0]
	testProviderISPB  = fakeISPBs[1]
	testMarketISPB    = fakeISPBs[2]
	testConnectedISPB = fakeISPBs[3]
	testUnlistedISPB  = fakeISPBs[4]
)

func testSourceConfig() config.CashflowConfig {
	return config.CashflowConfig{
		SalaryISPBs:        []string{testSalaryISPB},
		ProviderCompanyIDs: []string{fakeCompanyDigits},
		ProviderISPBs:      []string{testProviderISPB},
		MarketplaceISPBs:   []string{testMarketISPB},
		ConnectedISPBs:     []string{testConnectedISPB},
	}
}

func TestClassifySource(t *testing.T) {
	full := testSourceConfig()
	noOwn := map[string]struct{}{}
	noLists := config.CashflowConfig{}

	salaryConnected := testSourceConfig()
	salaryConnected.ConnectedISPBs = []string{testSalaryISPB}

	providerConnected := testSourceConfig()
	providerConnected.ConnectedISPBs = []string{testProviderISPB}

	tests := []struct {
		name         string
		txType       string
		payerDoc     string
		payerISPB    string
		receiverDoc  string
		receiverISPB string
		own          map[string]struct{}
		cfg          config.CashflowConfig
		want         string
	}{
		{
			name:      "salary credit from own cpf at salary ispb",
			txType:    "CREDIT",
			payerDoc:  testOwnCPF,
			payerISPB: testSalaryISPB,
			own:       testOwnSet,
			cfg:       full,
			want:      "salary",
		},
		{
			name:         "salary ispb on debit is own_elsewhere",
			txType:       "DEBIT",
			receiverDoc:  testOwnCPF,
			receiverISPB: testSalaryISPB,
			own:          testOwnSet,
			cfg:          full,
			want:         "own_elsewhere",
		},
		{
			name:      "provider company formatted payer at any ispb",
			txType:    "CREDIT",
			payerDoc:  fakeCompanyFormatted,
			payerISPB: testProviderISPB,
			own:       testOwnSet,
			cfg:       full,
			want:      "rsu",
		},
		{
			name:      "provider company formatted payer with empty ispb",
			txType:    "CREDIT",
			payerDoc:  fakeCompanyFormatted,
			payerISPB: "",
			own:       testOwnSet,
			cfg:       full,
			want:      "rsu",
		},
		{
			name:      "provider company formatted payer at unlisted ispb",
			txType:    "CREDIT",
			payerDoc:  fakeCompanyFormatted,
			payerISPB: testUnlistedISPB,
			own:       testOwnSet,
			cfg:       full,
			want:      "rsu",
		},
		{
			name:      "provider company digits-only payer",
			txType:    "CREDIT",
			payerDoc:  fakeCompanyDigits,
			payerISPB: "00000000",
			own:       testOwnSet,
			cfg:       full,
			want:      "rsu",
		},
		{
			name:      "provider via own cpf at provider ispb",
			txType:    "CREDIT",
			payerDoc:  testOwnCPF,
			payerISPB: testProviderISPB,
			own:       testOwnSet,
			cfg:       full,
			want:      "rsu",
		},
		{
			name:      "non-own payer at provider ispb is empty",
			txType:    "CREDIT",
			payerDoc:  testOtherCPF,
			payerISPB: testProviderISPB,
			own:       testOwnSet,
			cfg:       full,
			want:      "",
		},
		{
			name:      "non-own payer at settlement ispb in no list is empty",
			txType:    "CREDIT",
			payerDoc:  testOtherCPF,
			payerISPB: testUnlistedISPB,
			own:       testOwnSet,
			cfg:       full,
			want:      "",
		},
		{
			name:      "masked company payer never matches",
			txType:    "CREDIT",
			payerDoc:  "**" + fakeCompanyFormatted[2:],
			payerISPB: "",
			own:       testOwnSet,
			cfg:       full,
			want:      "",
		},
		{
			name:      "masked company payer at provider ispb never matches",
			txType:    "CREDIT",
			payerDoc:  "**" + fakeCompanyFormatted[2:],
			payerISPB: testProviderISPB,
			own:       testOwnSet,
			cfg:       full,
			want:      "",
		},
		{
			name:      "masked cpf payer at provider ispb never matches",
			txType:    "CREDIT",
			payerDoc:  "***.***.***-**",
			payerISPB: testProviderISPB,
			own:       testOwnSet,
			cfg:       full,
			want:      "",
		},
		{
			name:      "masked cpf payer at salary ispb never matches",
			txType:    "CREDIT",
			payerDoc:  "***.***.***-**",
			payerISPB: testSalaryISPB,
			own:       testOwnSet,
			cfg:       full,
			want:      "",
		},
		{
			name:      "marketplace credit from own cpf is other_income",
			txType:    "CREDIT",
			payerDoc:  testOwnCPF,
			payerISPB: testMarketISPB,
			own:       testOwnSet,
			cfg:       full,
			want:      "other_income",
		},
		{
			name:      "connected credit from own cpf is own_connected",
			txType:    "CREDIT",
			payerDoc:  testOwnCPF,
			payerISPB: testConnectedISPB,
			own:       testOwnSet,
			cfg:       full,
			want:      "own_connected",
		},
		{
			name:         "connected debit to own cpf is own_connected",
			txType:       "DEBIT",
			receiverDoc:  testOwnCPF,
			receiverISPB: testConnectedISPB,
			own:          testOwnSet,
			cfg:          full,
			want:         "own_connected",
		},
		{
			name:      "unknown ispb credit from own cpf is own_elsewhere",
			txType:    "CREDIT",
			payerDoc:  testOwnCPF,
			payerISPB: testUnlistedISPB,
			own:       testOwnSet,
			cfg:       full,
			want:      "own_elsewhere",
		},
		{
			name:         "unknown ispb debit to own cpf is own_elsewhere",
			txType:       "DEBIT",
			receiverDoc:  testOwnCPF,
			receiverISPB: testUnlistedISPB,
			own:          testOwnSet,
			cfg:          full,
			want:         "own_elsewhere",
		},
		{
			name:      "own cpf credit with empty ispb is empty",
			txType:    "CREDIT",
			payerDoc:  testOwnCPF,
			payerISPB: "",
			own:       testOwnSet,
			cfg:       full,
			want:      "",
		},
		{
			name:         "own cpf debit with empty ispb is empty",
			txType:       "DEBIT",
			receiverDoc:  testOwnCPF,
			receiverISPB: "",
			own:          testOwnSet,
			cfg:          full,
			want:         "",
		},
		{
			name:      "padded salary ispb is trimmed before matching",
			txType:    "CREDIT",
			payerDoc:  testOwnCPF,
			payerISPB: " " + testSalaryISPB + " ",
			own:       testOwnSet,
			cfg:       full,
			want:      "salary",
		},
		{
			name:      "masked ispb on own cpf credit is empty",
			txType:    "CREDIT",
			payerDoc:  testOwnCPF,
			payerISPB: "****",
			own:       testOwnSet,
			cfg:       full,
			want:      "",
		},
		{
			name:         "masked ispb on own cpf debit is empty",
			txType:       "DEBIT",
			receiverDoc:  testOwnCPF,
			receiverISPB: "****",
			own:          testOwnSet,
			cfg:          full,
			want:         "",
		},
		{
			name:      "partly masked ispb on own cpf credit is empty",
			txType:    "CREDIT",
			payerDoc:  testOwnCPF,
			payerISPB: testSalaryISPB[:7] + "*",
			own:       testOwnSet,
			cfg:       full,
			want:      "",
		},
		{
			name:      "whitespace ispb on own cpf credit is empty",
			txType:    "CREDIT",
			payerDoc:  testOwnCPF,
			payerISPB: "   ",
			own:       testOwnSet,
			cfg:       full,
			want:      "",
		},
		{
			name:         "whitespace ispb on own cpf debit is empty",
			txType:       "DEBIT",
			receiverDoc:  testOwnCPF,
			receiverISPB: "   ",
			own:          testOwnSet,
			cfg:          full,
			want:         "",
		},
		{
			name:      "six digit ispb on own cpf credit is empty",
			txType:    "CREDIT",
			payerDoc:  testOwnCPF,
			payerISPB: "360305",
			own:       testOwnSet,
			cfg:       full,
			want:      "",
		},
		{
			name:         "six digit ispb on own cpf debit is empty",
			txType:       "DEBIT",
			receiverDoc:  testOwnCPF,
			receiverISPB: "360305",
			own:          testOwnSet,
			cfg:          full,
			want:         "",
		},
		{
			name:      "nine digit ispb on own cpf credit is empty",
			txType:    "CREDIT",
			payerDoc:  testOwnCPF,
			payerISPB: testSalaryISPB + "1",
			own:       testOwnSet,
			cfg:       full,
			want:      "",
		},
		{
			name:      "salary ispb also in connected list is salary",
			txType:    "CREDIT",
			payerDoc:  testOwnCPF,
			payerISPB: testSalaryISPB,
			own:       testOwnSet,
			cfg:       salaryConnected,
			want:      "salary",
		},
		{
			name:         "salary ispb also in connected list is own_connected on debit",
			txType:       "DEBIT",
			receiverDoc:  testOwnCPF,
			receiverISPB: testSalaryISPB,
			own:          testOwnSet,
			cfg:          salaryConnected,
			want:         "own_connected",
		},
		{
			name:        "provider company as debit receiver is empty",
			txType:      "DEBIT",
			receiverDoc: fakeCompanyFormatted,
			own:         testOwnSet,
			cfg:         full,
			want:        "",
		},
		{
			name:      "unknown tx type with provider company payer is empty",
			txType:    "PIX",
			payerDoc:  fakeCompanyFormatted,
			payerISPB: testProviderISPB,
			own:       testOwnSet,
			cfg:       full,
			want:      "",
		},
		{
			name:      "unknown tx type with own cpf payer is empty",
			txType:    "",
			payerDoc:  testOwnCPF,
			payerISPB: testSalaryISPB,
			own:       testOwnSet,
			cfg:       full,
			want:      "",
		},
		{
			name:      "empty lists make salary rule inactive",
			txType:    "CREDIT",
			payerDoc:  testOwnCPF,
			payerISPB: testSalaryISPB,
			own:       testOwnSet,
			cfg:       noLists,
			want:      "own_elsewhere",
		},
		{
			name:      "empty lists make company rule inactive",
			txType:    "CREDIT",
			payerDoc:  fakeCompanyFormatted,
			payerISPB: testProviderISPB,
			own:       testOwnSet,
			cfg:       noLists,
			want:      "",
		},
		{
			name:      "empty own set blocks own cpf salary",
			txType:    "CREDIT",
			payerDoc:  testOwnCPF,
			payerISPB: testSalaryISPB,
			own:       noOwn,
			cfg:       full,
			want:      "",
		},
		{
			name:      "empty own set still allows company rule",
			txType:    "CREDIT",
			payerDoc:  fakeCompanyFormatted,
			payerISPB: testUnlistedISPB,
			own:       noOwn,
			cfg:       full,
			want:      "rsu",
		},
		{
			name:      "nil own set blocks own cpf rules",
			txType:    "CREDIT",
			payerDoc:  testOwnCPF,
			payerISPB: testConnectedISPB,
			own:       nil,
			cfg:       full,
			want:      "",
		},
		{
			name:         "debit to own cpf at provider ispb is provider_out",
			txType:       "DEBIT",
			receiverDoc:  testOwnCPF,
			receiverISPB: testProviderISPB,
			own:          testOwnSet,
			cfg:          full,
			want:         "provider_out",
		},
		{
			name:         "debit to own cpf at provider ispb also connected is provider_out",
			txType:       "DEBIT",
			receiverDoc:  testOwnCPF,
			receiverISPB: testProviderISPB,
			own:          testOwnSet,
			cfg:          providerConnected,
			want:         "provider_out",
		},
		{
			name:         "debit to non-own cpf at provider ispb is empty",
			txType:       "DEBIT",
			receiverDoc:  testOtherCPF,
			receiverISPB: testProviderISPB,
			own:          testOwnSet,
			cfg:          full,
			want:         "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := classifySource(tt.txType, tt.payerDoc, tt.payerISPB, tt.receiverDoc, tt.receiverISPB, tt.own, tt.cfg)
			if got != tt.want {
				t.Fatalf("classifySource() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDigitsOnlyCompany(t *testing.T) {
	tests := []struct {
		name   string
		value  string
		want   string
		wantOK bool
	}{
		{name: "formatted company id", value: fakeCompanyFormatted, want: fakeCompanyDigits, wantOK: true},
		{name: "digits only", value: fakeCompanyDigits, want: fakeCompanyDigits, wantOK: true},
		{name: "surrounding spaces trimmed", value: "  " + fakeCompanyFormatted + " ", want: fakeCompanyDigits, wantOK: true},
		{name: "inner spaces allowed", value: "99 888 777 0001 66", want: fakeCompanyDigits, wantOK: true},
		{name: "thirteen digits", value: fakeCompanyDigits[:13], want: "", wantOK: false},
		{name: "fifteen digits", value: fakeCompanyDigits + "1", want: "", wantOK: false},
		{name: "masked prefix with fourteen digits", value: "**" + fakeCompanyDigits, want: "", wantOK: false},
		{name: "masked suffix with fourteen digits", value: fakeCompanyDigits + "*", want: "", wantOK: false},
		{name: "masked middle", value: fakeCompanyFormatted[:14] + "*" + fakeCompanyFormatted[15:], want: "", wantOK: false},
		{name: "letter among digits", value: fakeCompanyDigits + "A", want: "", wantOK: false},
		{name: "empty", value: "", want: "", wantOK: false},
		{name: "whitespace only", value: "   ", want: "", wantOK: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := digitsOnlyCompany(tt.value)
			if got != tt.want || ok != tt.wantOK {
				t.Fatalf("digitsOnlyCompany() = (%q, %v), want (%q, %v)", got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

func FuzzDigitsOnlyCompany(f *testing.F) {
	f.Add(fakeCompanyFormatted)
	f.Add("**" + fakeCompanyDigits)
	f.Add("")
	f.Fuzz(func(t *testing.T, value string) {
		digits, ok := digitsOnlyCompany(value)
		if !ok {
			if digits != "" {
				t.Fatalf("rejected value returned digits %q", digits)
			}
			return
		}
		if len(digits) != 14 {
			t.Fatalf("accepted value returned %d digits", len(digits))
		}
		for _, r := range digits {
			if r < '0' || r > '9' {
				t.Fatalf("accepted value returned non-digit %q", r)
			}
		}
	})
}

func FuzzClassifySourceValues(f *testing.F) {
	f.Add("CREDIT", testOwnCPF, testSalaryISPB, "", "", "11111111111")
	f.Add("DEBIT", "", "", fakeCompanyFormatted, testProviderISPB, "11111111111")
	f.Add("CREDIT", "**"+fakeCompanyFormatted[2:], testProviderISPB, "", "", "11111111111")
	f.Fuzz(func(t *testing.T, txType, payerDoc, payerISPB, receiverDoc, receiverISPB, ownDigits string) {
		allowed := map[string]bool{"": true, "salary": true, "rsu": true, "other_income": true, "own_connected": true, "own_elsewhere": true, "provider_out": true}
		own := map[string]struct{}{ownDigits: {}}
		cfg := testSourceConfig()
		got := classifySource(txType, payerDoc, payerISPB, receiverDoc, receiverISPB, own, cfg)
		if !allowed[got] {
			t.Fatalf("classifySource() returned unknown class %q", got)
		}

		counterparty := receiverDoc
		if txType == "CREDIT" {
			counterparty = payerDoc
		}
		if txType != "CREDIT" && txType != "DEBIT" {
			if got != "" {
				t.Fatalf("unknown tx type classified as %q", got)
			}
			return
		}

		companyID, isCompany := digitsOnlyCompany(counterparty)
		isProvider := txType == "CREDIT" && isCompany && containsValue(cfg.ProviderCompanyIDs, companyID)
		if !isOwnDocument(counterparty, own) && !isProvider && got != "" {
			t.Fatalf("counterparty is neither own nor provider company but got %q", got)
		}
		if strings.Contains(counterparty, "*") && got != "" {
			t.Fatalf("masked counterparty classified as %q", got)
		}
	})
}
