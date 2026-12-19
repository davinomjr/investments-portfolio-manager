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
	tests := []struct {
		name        string
		txType      string
		payerDoc    string
		receiverDoc string
		want        ownTransferResult
	}{
		{name: "debit own receiver", txType: "DEBIT", payerDoc: "33333333333", receiverDoc: "11111111111", want: ownTransferOwn},
		{name: "debit own receiver formatted", txType: "DEBIT", payerDoc: "333.333.333-33", receiverDoc: "111.111.111-11", want: ownTransferOwn},
		{name: "credit own payer", txType: "CREDIT", payerDoc: "11111111111", receiverDoc: "33333333333", want: ownTransferOwn},
		{name: "credit own payer formatted", txType: "CREDIT", payerDoc: "222.222.222-22", receiverDoc: "444.444.444-44", want: ownTransferOwn},
		// The classifier takes no amount, so a zero-amount DEBIT is
		// decided by its type alone, exactly like any other DEBIT.
		{name: "debit own receiver zero amount style", txType: "DEBIT", payerDoc: "33333333333", receiverDoc: "11111111111", want: ownTransferOwn},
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
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyOwnTransfer(tc.txType, tc.payerDoc, tc.receiverDoc, own); got != tc.want {
				t.Errorf("classifyOwnTransfer(%q, %q, %q, own) = %d, want %d", tc.txType, tc.payerDoc, tc.receiverDoc, got, tc.want)
			}
		})
	}
}

// classifyOwnTransfer must hold for every input: with an empty own set it
// is always unknown, and with a non-empty set it is own only when the
// counterparty (or both sides) is an unmasked 11-digit document in the
// set — masked values and other digit counts never produce own.
func FuzzClassifyOwnTransfer(f *testing.F) {
	for _, seed := range []struct{ txType, payerDoc, receiverDoc string }{
		{"DEBIT", "33333333333", "11111111111"},
		{"DEBIT", "33333333333", "111.111.111-11"},
		{"CREDIT", "22222222222", "44444444444"},
		{"DEBIT", "11111111111", "22222222222"},
		{"CREDIT", "11111111111", "22222222222"},
		{"DEBIT", "***.111.111-**", "xxx11111111111"},
		{"PENDING", "11111111111", "22222222222"},
		{"", "", ""},
	} {
		f.Add(seed.txType, seed.payerDoc, seed.receiverDoc)
	}
	own := map[string]struct{}{
		"11111111111": {},
		"22222222222": {},
	}
	isOwn := func(value string) bool {
		if value == "" || strings.ContainsAny(value, "*xX•") {
			return false
		}
		var digits strings.Builder
		for _, r := range value {
			if r >= '0' && r <= '9' {
				digits.WriteRune(r)
			}
		}
		if len(digits.String()) != 11 {
			return false
		}
		_, ok := own[digits.String()]
		return ok
	}
	f.Fuzz(func(t *testing.T, txType, payerDoc, receiverDoc string) {
		if got := classifyOwnTransfer(txType, payerDoc, receiverDoc, nil); got != ownTransferUnknown {
			t.Errorf("classifyOwnTransfer(%q, %q, %q, nil) = %d, want unknown %d", txType, payerDoc, receiverDoc, got, ownTransferUnknown)
		}
		if got := classifyOwnTransfer(txType, payerDoc, receiverDoc, map[string]struct{}{}); got != ownTransferUnknown {
			t.Errorf("classifyOwnTransfer(%q, %q, %q, empty) = %d, want unknown %d", txType, payerDoc, receiverDoc, got, ownTransferUnknown)
		}
		got := classifyOwnTransfer(txType, payerDoc, receiverDoc, own)
		if got == ownTransferUnknown {
			t.Errorf("classifyOwnTransfer(%q, %q, %q, own) = unknown, want own or notOwn with a non-empty own set", txType, payerDoc, receiverDoc)
			return
		}
		if got != ownTransferOwn {
			return
		}
		bothOwn := isOwn(payerDoc) && isOwn(receiverDoc)
		switch txType {
		case "DEBIT":
			if !isOwn(receiverDoc) && !bothOwn {
				t.Errorf("classifyOwnTransfer(%q, %q, %q, own) = own, but receiver is not an unmasked own document and both sides are not own", txType, payerDoc, receiverDoc)
			}
		case "CREDIT":
			if !isOwn(payerDoc) && !bothOwn {
				t.Errorf("classifyOwnTransfer(%q, %q, %q, own) = own, but payer is not an unmasked own document and both sides are not own", txType, payerDoc, receiverDoc)
			}
		default:
			if !bothOwn {
				t.Errorf("classifyOwnTransfer(%q, %q, %q, own) = own, but type is neither DEBIT nor CREDIT and both sides are not own", txType, payerDoc, receiverDoc)
			}
		}
	})
}
