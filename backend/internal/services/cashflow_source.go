package services

import (
	"strings"

	"investments-portfolio-manager/backend/internal/config"
)

// classifySource derives the source class of one bank transaction. It is pure:
// documents and ISPBs are compared in memory and never logged or returned.
// An ISPB alone never decides a class, because a settlement bank is shared by
// many payers.
func classifySource(txType, payerDoc, payerISPB, receiverDoc, receiverISPB string, own map[string]struct{}, cfg config.CashflowConfig) string {
	var doc, ispb string
	switch txType {
	case "CREDIT":
		doc, ispb = payerDoc, payerISPB
		if companyID, ok := digitsOnlyCompany(payerDoc); ok && containsValue(cfg.ProviderCompanyIDs, companyID) {
			return "rsu"
		}
	case "DEBIT":
		doc, ispb = receiverDoc, receiverISPB
	default:
		return ""
	}

	if ispb == "" || !isOwnDocument(doc, own) {
		return ""
	}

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
	if containsValue(cfg.ConnectedISPBs, ispb) {
		return "own_connected"
	}
	return "own_elsewhere"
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
