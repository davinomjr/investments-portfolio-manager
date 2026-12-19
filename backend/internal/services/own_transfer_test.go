package services

import (
	"strings"
	"testing"
)

// Fake documents only: the own CPFs below are 111.111.111-11 and
// 222.222.222-22; third parties are 333.333.333-33 and 444.444.444-44.

func TestClassifyOwnTransferCounterpartyRule(t *testing.T) {
	own := map[string]struct{}{
		"11111111111": {},
		"22222222222": {},
	}
	// Amounts are not an input: the classifier takes no amount, so a
	// zero-amount transaction is decided by its type alone, exactly like
	// any other transaction of that type.
	tests := []struct {
		name        string
		txType      string
		payerDoc    string
		receiverDoc string
		want        ownTransferResult
	}{
		{name: "debit own receiver", txType: "DEBIT", payerDoc: "33333333333", receiverDoc: "11111111111", want: ownTransferOwn},
		{name: "debit own receiver formatted", txType: "DEBIT", payerDoc: "333.333.333-33", receiverDoc: "111.111.111-11", want: ownTransferOwn},
		{name: "debit own receiver surrounding spaces", txType: "DEBIT", payerDoc: "33333333333", receiverDoc: " 111.111.111-11 ", want: ownTransferOwn},
		{name: "credit own payer", txType: "CREDIT", payerDoc: "11111111111", receiverDoc: "33333333333", want: ownTransferOwn},
		{name: "credit own payer formatted", txType: "CREDIT", payerDoc: "222.222.222-22", receiverDoc: "444.444.444-44", want: ownTransferOwn},
		{name: "credit own payer surrounding spaces", txType: "CREDIT", payerDoc: " 22222222222 ", receiverDoc: "44444444444", want: ownTransferOwn},
		{name: "debit only payer own", txType: "DEBIT", payerDoc: "11111111111", receiverDoc: "33333333333", want: ownTransferNotOwn},
		{name: "credit only receiver own", txType: "CREDIT", payerDoc: "33333333333", receiverDoc: "11111111111", want: ownTransferNotOwn},
		{name: "debit third party receiver", txType: "DEBIT", payerDoc: "33333333333", receiverDoc: "44444444444", want: ownTransferNotOwn},
		{name: "credit third party payer", txType: "CREDIT", payerDoc: "44444444444", receiverDoc: "33333333333", want: ownTransferNotOwn},
		{name: "debit counterparty absent", txType: "DEBIT", payerDoc: "33333333333", receiverDoc: "", want: ownTransferNotOwn},
		{name: "credit counterparty absent", txType: "CREDIT", payerDoc: "", receiverDoc: "33333333333", want: ownTransferNotOwn},
		{name: "debit both documents absent", txType: "DEBIT", payerDoc: "", receiverDoc: "", want: ownTransferNotOwn},
		{name: "credit both documents absent", txType: "CREDIT", payerDoc: "", receiverDoc: "", want: ownTransferNotOwn},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyOwnTransfer(tc.txType, tc.payerDoc, tc.receiverDoc, own); got != tc.want {
				t.Errorf("classifyOwnTransfer(%q, %q, %q, own) = %d, want %d", tc.txType, tc.payerDoc, tc.receiverDoc, got, tc.want)
			}
		})
	}
}

func TestClassifyOwnTransferMaskedAndCNPJ(t *testing.T) {
	own := map[string]struct{}{
		"11111111111": {},
	}
	tests := []struct {
		name        string
		txType      string
		payerDoc    string
		receiverDoc string
		want        ownTransferResult
	}{
		{name: "debit masked receiver stars", txType: "DEBIT", payerDoc: "33333333333", receiverDoc: "***.111.111-**", want: ownTransferNotOwn},
		{name: "debit masked receiver x", txType: "DEBIT", payerDoc: "33333333333", receiverDoc: "xxx.111.111-xx", want: ownTransferNotOwn},
		{name: "debit masked receiver uppercase X", txType: "DEBIT", payerDoc: "33333333333", receiverDoc: "XXX.111.111-XX", want: ownTransferNotOwn},
		{name: "debit masked receiver bullet", txType: "DEBIT", payerDoc: "33333333333", receiverDoc: "•••.111.111-••", want: ownTransferNotOwn},
		{name: "debit masked receiver with eleven digits", txType: "DEBIT", payerDoc: "33333333333", receiverDoc: "xxx11111111111", want: ownTransferNotOwn},
		{name: "debit masked receiver hashes with eleven digits", txType: "DEBIT", payerDoc: "33333333333", receiverDoc: "###11111111111", want: ownTransferNotOwn},
		{name: "debit masked receiver question mark with eleven digits", txType: "DEBIT", payerDoc: "33333333333", receiverDoc: "?11111111111", want: ownTransferNotOwn},
		{name: "credit masked payer stars", txType: "CREDIT", payerDoc: "***11111111111", receiverDoc: "33333333333", want: ownTransferNotOwn},
		{name: "credit masked payer x", txType: "CREDIT", payerDoc: "xxx.111.111-xx", receiverDoc: "33333333333", want: ownTransferNotOwn},
		{name: "debit own payer masked receiver", txType: "DEBIT", payerDoc: "11111111111", receiverDoc: "***.111.111-**", want: ownTransferNotOwn},
		{name: "debit cnpj receiver starting with own cpf digits", txType: "DEBIT", payerDoc: "33333333333", receiverDoc: "11111111111000", want: ownTransferNotOwn},
		{name: "debit cnpj receiver formatted", txType: "DEBIT", payerDoc: "33333333333", receiverDoc: "11.111.111/0001-11", want: ownTransferNotOwn},
		{name: "credit cnpj payer containing own cpf digits", txType: "CREDIT", payerDoc: "11111111111000", receiverDoc: "33333333333", want: ownTransferNotOwn},
		{name: "debit ten digit receiver", txType: "DEBIT", payerDoc: "33333333333", receiverDoc: "1111111111", want: ownTransferNotOwn},
		{name: "debit twelve digit receiver", txType: "DEBIT", payerDoc: "33333333333", receiverDoc: "111111111111", want: ownTransferNotOwn},
		{name: "credit ten digit payer", txType: "CREDIT", payerDoc: "1111111111", receiverDoc: "33333333333", want: ownTransferNotOwn},
		{name: "credit twelve digit payer", txType: "CREDIT", payerDoc: "111111111111", receiverDoc: "33333333333", want: ownTransferNotOwn},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyOwnTransfer(tc.txType, tc.payerDoc, tc.receiverDoc, own); got != tc.want {
				t.Errorf("classifyOwnTransfer(%q, %q, %q, own) = %d, want %d", tc.txType, tc.payerDoc, tc.receiverDoc, got, tc.want)
			}
		})
	}
}

func TestClassifyOwnTransferBothSidesOwn(t *testing.T) {
	own := map[string]struct{}{
		"11111111111": {},
		"22222222222": {},
	}
	tests := []struct {
		name        string
		txType      string
		payerDoc    string
		receiverDoc string
		want        ownTransferResult
	}{
		{name: "debit both sides own", txType: "DEBIT", payerDoc: "11111111111", receiverDoc: "22222222222", want: ownTransferOwn},
		{name: "credit both sides own", txType: "CREDIT", payerDoc: "22222222222", receiverDoc: "11111111111", want: ownTransferOwn},
		{name: "debit both sides own formatted", txType: "DEBIT", payerDoc: "111.111.111-11", receiverDoc: "222.222.222-22", want: ownTransferOwn},
		{name: "credit both sides same own document", txType: "CREDIT", payerDoc: "111.111.111-11", receiverDoc: "11111111111", want: ownTransferOwn},
		{name: "debit only payer own both present", txType: "DEBIT", payerDoc: "11111111111", receiverDoc: "33333333333", want: ownTransferNotOwn},
		{name: "debit only receiver own both present", txType: "DEBIT", payerDoc: "33333333333", receiverDoc: "22222222222", want: ownTransferOwn},
		{name: "credit only payer own both present", txType: "CREDIT", payerDoc: "22222222222", receiverDoc: "44444444444", want: ownTransferOwn},
		{name: "credit only receiver own both present", txType: "CREDIT", payerDoc: "44444444444", receiverDoc: "22222222222", want: ownTransferNotOwn},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyOwnTransfer(tc.txType, tc.payerDoc, tc.receiverDoc, own); got != tc.want {
				t.Errorf("classifyOwnTransfer(%q, %q, %q, own) = %d, want %d", tc.txType, tc.payerDoc, tc.receiverDoc, got, tc.want)
			}
		})
	}
}

func TestClassifyOwnTransferEmptyOwnSetIsUnknown(t *testing.T) {
	tests := []struct {
		name        string
		txType      string
		payerDoc    string
		receiverDoc string
		own         map[string]struct{}
		want        ownTransferResult
	}{
		{name: "nil set debit own receiver", txType: "DEBIT", payerDoc: "33333333333", receiverDoc: "11111111111", own: nil, want: ownTransferUnknown},
		{name: "nil set credit own payer", txType: "CREDIT", payerDoc: "11111111111", receiverDoc: "33333333333", own: nil, want: ownTransferUnknown},
		{name: "nil set both sides own documents", txType: "DEBIT", payerDoc: "11111111111", receiverDoc: "22222222222", own: nil, want: ownTransferUnknown},
		{name: "nil set third party", txType: "DEBIT", payerDoc: "33333333333", receiverDoc: "44444444444", own: nil, want: ownTransferUnknown},
		{name: "nil set unknown type", txType: "PENDING", payerDoc: "11111111111", receiverDoc: "11111111111", own: nil, want: ownTransferUnknown},
		{name: "nil set absent documents", txType: "CREDIT", payerDoc: "", receiverDoc: "", own: nil, want: ownTransferUnknown},
		{name: "empty set debit own receiver", txType: "DEBIT", payerDoc: "33333333333", receiverDoc: "111.111.111-11", own: map[string]struct{}{}, want: ownTransferUnknown},
		{name: "empty set credit own payer", txType: "CREDIT", payerDoc: "111.111.111-11", receiverDoc: "33333333333", own: map[string]struct{}{}, want: ownTransferUnknown},
		{name: "empty set both sides own documents", txType: "CREDIT", payerDoc: "22222222222", receiverDoc: "11111111111", own: map[string]struct{}{}, want: ownTransferUnknown},
		{name: "empty set empty type", txType: "", payerDoc: "11111111111", receiverDoc: "22222222222", own: map[string]struct{}{}, want: ownTransferUnknown},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyOwnTransfer(tc.txType, tc.payerDoc, tc.receiverDoc, tc.own); got != tc.want {
				t.Errorf("classifyOwnTransfer(%q, %q, %q, own) = %d, want %d", tc.txType, tc.payerDoc, tc.receiverDoc, got, tc.want)
			}
		})
	}
}

func TestClassifyOwnTransferUnknownType(t *testing.T) {
	own := map[string]struct{}{
		"11111111111": {},
		"22222222222": {},
	}
	tests := []struct {
		name        string
		txType      string
		payerDoc    string
		receiverDoc string
		want        ownTransferResult
	}{
		{name: "empty type own receiver", txType: "", payerDoc: "33333333333", receiverDoc: "11111111111", want: ownTransferNotOwn},
		{name: "empty type own payer", txType: "", payerDoc: "11111111111", receiverDoc: "33333333333", want: ownTransferNotOwn},
		{name: "pending type own receiver", txType: "PENDING", payerDoc: "33333333333", receiverDoc: "22222222222", want: ownTransferNotOwn},
		{name: "pending type own payer", txType: "PENDING", payerDoc: "22222222222", receiverDoc: "44444444444", want: ownTransferNotOwn},
		{name: "empty type third parties", txType: "", payerDoc: "33333333333", receiverDoc: "44444444444", want: ownTransferNotOwn},
		{name: "pending type absent documents", txType: "PENDING", payerDoc: "", receiverDoc: "", want: ownTransferNotOwn},
		{name: "pending type both sides own", txType: "PENDING", payerDoc: "11111111111", receiverDoc: "22222222222", want: ownTransferOwn},
		{name: "empty type both sides own", txType: "", payerDoc: "222.222.222-22", receiverDoc: "111.111.111-11", want: ownTransferOwn},
		{name: "lowercase debit own receiver", txType: "debit", payerDoc: "33333333333", receiverDoc: "11111111111", want: ownTransferNotOwn},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyOwnTransfer(tc.txType, tc.payerDoc, tc.receiverDoc, own); got != tc.want {
				t.Errorf("classifyOwnTransfer(%q, %q, %q, own) = %d, want %d", tc.txType, tc.payerDoc, tc.receiverDoc, got, tc.want)
			}
		})
	}
}

// classifyOwnTransfer must hold for every input, checked two ways against
// an oracle written independently of the implementation below: with an
// empty own set the result is always unknown, and with a non-empty set the
// result must equal the oracle's answer for every input, not merely avoid
// producing own where the oracle would not.
func FuzzClassifyOwnTransfer(f *testing.F) {
	for _, seed := range []struct{ txType, payerDoc, receiverDoc string }{
		{"DEBIT", "33333333333", "11111111111"},
		{"DEBIT", "33333333333", "111.111.111-11"},
		{"DEBIT", "33333333333", " 11111111111 "},
		{"CREDIT", "22222222222", "44444444444"},
		{"DEBIT", "11111111111", "22222222222"},
		{"CREDIT", "11111111111", "22222222222"},
		{"DEBIT", "***.111.111-**", "xxx11111111111"},
		{"DEBIT", "33333333333", "###11111111111"},
		{"PENDING", "11111111111", "22222222222"},
		{"debit", "33333333333", "11111111111"},
		{"", "", ""},
	} {
		f.Add(seed.txType, seed.payerDoc, seed.receiverDoc)
	}
	own := map[string]struct{}{
		"11111111111": {},
		"22222222222": {},
	}
	// Oracle, written from the allowlist rule rather than by calling (or
	// mirroring the structure of) the implementation: after trimming, a
	// document counts as own only when every byte is an ASCII digit or one
	// of '.', '-', '/' or ' ', the digit count is exactly 11, and those
	// digits are in the own set.
	oracleIsOwn := func(value string) bool {
		trimmed := strings.TrimSpace(value)
		digits := make([]byte, 0, len(trimmed))
		for i := 0; i < len(trimmed); i++ {
			c := trimmed[i]
			switch {
			case c >= '0' && c <= '9':
				digits = append(digits, c)
			case c == '.' || c == '-' || c == '/' || c == ' ':
				// Allowed separator: not a digit.
			default:
				return false
			}
		}
		if len(digits) != 11 {
			return false
		}
		_, ok := own[string(digits)]
		return ok
	}
	want := func(txType, payerDoc, receiverDoc string) ownTransferResult {
		payerOwn, receiverOwn := oracleIsOwn(payerDoc), oracleIsOwn(receiverDoc)
		switch {
		case payerOwn && receiverOwn:
			return ownTransferOwn
		case txType == "DEBIT" && receiverOwn:
			return ownTransferOwn
		case txType == "CREDIT" && payerOwn:
			return ownTransferOwn
		default:
			return ownTransferNotOwn
		}
	}
	f.Fuzz(func(t *testing.T, txType, payerDoc, receiverDoc string) {
		if got := classifyOwnTransfer(txType, payerDoc, receiverDoc, nil); got != ownTransferUnknown {
			t.Errorf("classifyOwnTransfer(%q, %q, %q, nil) = %d, want unknown %d", txType, payerDoc, receiverDoc, got, ownTransferUnknown)
		}
		if got := classifyOwnTransfer(txType, payerDoc, receiverDoc, map[string]struct{}{}); got != ownTransferUnknown {
			t.Errorf("classifyOwnTransfer(%q, %q, %q, empty) = %d, want unknown %d", txType, payerDoc, receiverDoc, got, ownTransferUnknown)
		}
		if got, want := classifyOwnTransfer(txType, payerDoc, receiverDoc, own), want(txType, payerDoc, receiverDoc); got != want {
			t.Errorf("classifyOwnTransfer(%q, %q, %q, own) = %d, want %d (oracle)", txType, payerDoc, receiverDoc, got, want)
		}
	})
}
