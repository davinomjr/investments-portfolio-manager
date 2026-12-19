package services

import "strings"

// ownTransferResult is the outcome of classifyOwnTransfer. The caller
// (a later PR) stores own for own transfers, notOwn for transfers to or
// from a third party, and leaves any stored own_transfer untouched for
// unknown, which happens when no own documents are available at all.
type ownTransferResult int

const (
	ownTransferUnknown ownTransferResult = iota
	ownTransferOwn
	ownTransferNotOwn
)

// classifyOwnTransfer decides, purely from the transaction type and the
// payer/receiver document values Pluggy sends, whether the transaction is
// a transfer between the owner's own accounts (owner decision 1 in
// plan-1a). It does no database or HTTP work and never logs or returns a
// document value; the documents exist only as the caller's strings and the
// digits-only keys of own.
//
// The counterparty is the receiver for a DEBIT and the payer for a CREDIT.
// The type is used rather than the amount's sign, so a zero-amount
// transaction classifies the same as any other of its type; any other
// type is notOwn. Independently of the type, both sides being present,
// valid 11-digit documents in own also classifies as own. A masked
// counterparty value ('*', 'x'/'X' or '•') or one whose digits are not
// exactly 11 (for example a 14-digit CNPJ) never matches and is notOwn,
// as is an absent counterparty document.
//
// When own is empty (nil or len 0) the result is always unknown, for every
// input: with no own documents to compare against, the caller must leave
// any stored own_transfer untouched instead of writing 0.
func classifyOwnTransfer(txType, payerDoc, receiverDoc string, own map[string]struct{}) ownTransferResult {
	if len(own) == 0 {
		return ownTransferUnknown
	}
	if isOwnDocument(payerDoc, own) && isOwnDocument(receiverDoc, own) {
		return ownTransferOwn
	}
	switch txType {
	case "DEBIT":
		if isOwnDocument(receiverDoc, own) {
			return ownTransferOwn
		}
	case "CREDIT":
		if isOwnDocument(payerDoc, own) {
			return ownTransferOwn
		}
	default:
		return ownTransferNotOwn
	}
	return ownTransferNotOwn
}

// isOwnDocument reports whether value is an unmasked document whose digits
// are exactly 11 and present in own. digitsOnlyCPF already rejects masked
// '*' values and every length other than 11; the mask characters 'x', 'X'
// and '•' are rejected here as well, because stripping them could leave
// 11 digits that were never a real document.
func isOwnDocument(value string, own map[string]struct{}) bool {
	if value == "" || strings.ContainsAny(value, "*xX•") {
		return false
	}
	digits, ok := digitsOnlyCPF(value)
	if !ok {
		return false
	}
	_, ok = own[digits]
	return ok
}
