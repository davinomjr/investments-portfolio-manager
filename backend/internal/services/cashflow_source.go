package services

import (
	"strings"

	"investments-portfolio-manager/backend/internal/config"
)

// classifySource derives the source class of one bank transaction. It is pure
// and never logs or returns a document or ISPB. An ISPB alone never decides a
// class: settlement banks are shared by many payers.
func classifySource(txType, payerDoc, payerISPB, receiverDoc, receiverISPB string, own map[string]struct{}, cfg config.CashflowConfig) string {
	var doc, rawISPB string
	switch txType {
	case "CREDIT":
		doc, rawISPB = payerDoc, payerISPB
		if companyID, ok := digitsOnlyCompany(payerDoc); ok && containsValue(cfg.ProviderCompanyIDs, companyID) {
			return "rsu"
		}
	case "DEBIT":
		doc, rawISPB = receiverDoc, receiverISPB
	default:
		return ""
	}

	ispb, ok := validISPB(rawISPB)
	if !ok || !isOwnDocument(doc, own) {
		return ""
	}

	// Income rules win over the connected list on purpose.
	if txType == "CREDIT" {
		switch {
		case containsValue(cfg.SalaryISPBs, ispb):
			return "salary"
		case containsValue(cfg.ProviderISPBs, ispb):
			return "rsu"
		case containsValue(cfg.MarketplaceISPBs, ispb):
			return "other_income"
		}
	}
	// A debit at a provider ISPB is money sent to the provider; it must not fall to own_connected.
	if txType == "DEBIT" && containsValue(cfg.ProviderISPBs, ispb) {
		return "provider_out"
	}
	if containsValue(cfg.ConnectedISPBs, ispb) {
		return "own_connected"
	}
	return "own_elsewhere"
}

// validISPB trims spaces and accepts only exactly 8 ASCII digits, so masked,
// blank and short ISPBs can never place a transaction.
func validISPB(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	if len(trimmed) != 8 {
		return "", false
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] < '0' || trimmed[i] > '9' {
			return "", false
		}
	}
	return trimmed, true
}

// digitsOnlyCompany returns the digits of a company id when exactly 14 remain.
// The allowlist matches digitsOnlyCPF: a mask character such as '*' rejects
// the value even if 14 digits survive.
func digitsOnlyCompany(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	var b strings.Builder
	b.Grow(len(trimmed))
	for _, r := range trimmed {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '.' || r == '-' || r == '/' || r == ' ':
			// Accepted separator: contributes no digit.
		default:
			return "", false
		}
	}
	digits := b.String()
	if len(digits) != 14 {
		return "", false
	}
	return digits, true
}

func containsValue(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}
