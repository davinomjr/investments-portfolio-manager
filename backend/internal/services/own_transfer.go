package services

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
// transaction classifies the same as any other of its type. Independently
// of the type, both sides being present, valid 11-digit documents in own
// also classifies as own; any other type is notOwn unless both sides are
// present and both own. A counterparty value outside the digitsOnlyCPF
// allowlist (digits plus '.', '-', '/' and spaces, after trimming) or
// whose digits are not exactly 11 (for example a 14-digit CNPJ) never
// matches and is notOwn, as is an absent counterparty document.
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
	}
	return ownTransferNotOwn
}

// isOwnDocument reports whether value is an accepted document (see
// digitsOnlyCPF for the allowlist and the 11-digit requirement) whose
// digits are present in own. Masked or otherwise disallowed values never
// reach the membership test, so stripping mask characters can never turn
// them into a real document.
func isOwnDocument(value string, own map[string]struct{}) bool {
	digits, ok := digitsOnlyCPF(value)
	if !ok {
		return false
	}
	_, ok = own[digits]
	return ok
}
