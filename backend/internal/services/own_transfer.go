package services

type ownTransferResult int

const (
	ownTransferUnknown ownTransferResult = iota
	ownTransferOwn
	ownTransferNotOwn
)

// classifyOwnTransfer is pure and never logs or returns a document value.
// The counterparty is the receiver for DEBIT and the payer for CREDIT, but
// both sides own is own for any type. Empty own is unknown: the caller must
// keep any stored own_transfer.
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

// isOwnDocument runs the digitsOnlyCPF allowlist first, so a masked value
// can never be stripped down to an own document.
func isOwnDocument(value string, own map[string]struct{}) bool {
	digits, ok := digitsOnlyCPF(value)
	if !ok {
		return false
	}
	_, ok = own[digits]
	return ok
}
