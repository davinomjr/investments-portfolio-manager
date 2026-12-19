package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math/big"
	"strconv"
	"strings"
	"time"
)

// errPluggyTransactionsUpsert marks a failure to write Pluggy transactions
// to the database. It mirrors errPluggyAccountsUpsert: the underlying
// driver error is never wrapped or returned, because it could carry
// SQL/driver detail (and, in principle, bound values) that must not reach
// job details. Callers can tell a DB failure apart from a decode failure
// with errors.Is.
var errPluggyTransactionsUpsert = errors.New("transactions upsert failed")

// errPluggyTransactionInvalid is the only error text a bad transaction
// record produces. A record can carry personal data (descriptions, and
// documents in paymentData), so decode and date errors are reported with
// this fixed text only: never the raw JSON, never a field value, never
// the underlying encoding/json or time error.
var errPluggyTransactionInvalid = errors.New("pluggy transaction invalid")

// pluggyExecer is the smallest database surface the transactions upsert
// needs. Both *sql.DB and *sql.Tx satisfy it, so a caller can run the
// upsert either directly or inside its own transaction (PR 10 runs it
// inside the per-account transaction, together with the PENDING delete
// and history_complete_at). The upsert never begins or commits a
// transaction itself.
type pluggyExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// pluggyTransactionRow is one mapped Pluggy transaction, ready to bind to
// the transactions table. Amount, type and status are stored exactly as
// Pluggy sent them (bank DEBIT is negative and card DEBIT is positive:
// the sign is never flipped). Date and PurchaseDate are BRT calendar
// days (YYYY-MM-DD); BillPostDate and BillForecastMonth are stored as
// sent. Description and DescriptionRaw are already CPF-masked.
//
// There is deliberately no payer/receiver document field: counterparty
// documents exist only as local strings inside mapPluggyTransaction
// while classifyOwnTransfer runs. They are never stored, logged or put
// in an error, and no column holds them.
//
// ownTransferKnown is false exactly when classifyOwnTransfer returned
// ownTransferUnknown (the own set was empty). In that case OwnTransfer
// is 0 and an upsert must leave an existing row's own_transfer untouched
// (a new row still gets 0). When ownTransferKnown is true, OwnTransfer
// is the classified 0/1 and an upsert always writes it.
type pluggyTransactionRow struct {
	ID                    string
	AccountID             string
	Date                  string
	PurchaseDate          string
	BillPostDate          string
	BillForecastMonth     string
	Description           string
	DescriptionRaw        string
	Amount                float64
	AmountAccountCurrency *float64
	Currency              string
	Type                  string
	Status                string
	PluggyCategory        string
	PluggyCategoryID      string
	InstallmentNumber     *int
	TotalInstallments     *int
	BillID                string
	OwnTransfer           int
	PaymentMethod         string
	PayeeMCC              string
	OperationType         string
	UpdatedAt             string
	SyncedAt              string
	ownTransferKnown      bool
}

// pluggyFlexString decodes a JSON string or a JSON number into a string.
// Pluggy sends some identifier fields (categoryId, billId, payeeMCC) as
// strings, but a numeric spelling of the same value must not fail the
// whole record; anything else (bool, object, array) is a decode error,
// reported by the caller as errPluggyTransactionInvalid. A JSON null
// decodes to "". Surrounding spaces are trimmed from decoded string
// values. A numeric literal whose value is an integer is normalised to
// that integer's decimal form ("5411.0" becomes "5411"), but only when
// the literal has no exponent and at most 18 digits in total; a numeric
// literal with a fractional part is kept exactly as written ("5411.50"
// stays "5411.50"), and so is any literal with an exponent or with more
// than 18 digits — exponents are never expanded, so "1e999999" stays
// "1e999999". Within that bound big.Rat is used for the numeric check
// so the normalisation is exact, never through a float64.
type pluggyFlexString string

// pluggyFlexStringMaxDigits bounds numeric normalisation (see above):
// only literals with at most this many digits in total are normalised.
const pluggyFlexStringMaxDigits = 18

func (s *pluggyFlexString) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		*s = ""
		return nil
	}
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		*s = pluggyFlexString(strings.TrimSpace(text))
		return nil
	}
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return errPluggyTransactionInvalid
	}
	if c := trimmed[0]; (c >= '0' && c <= '9') || c == '-' {
		// Validate the literal syntax without evaluating its magnitude:
		// json.Number keeps the literal text, so a huge exponent is
		// never expanded into a giant integer.
		var number json.Number
		if err := json.Unmarshal(data, &number); err != nil {
			return errPluggyTransactionInvalid
		}
		if strings.ContainsAny(trimmed, "eE") {
			*s = pluggyFlexString(trimmed)
			return nil
		}
		digitCount := 0
		for i := 0; i < len(trimmed); i++ {
			if trimmed[i] >= '0' && trimmed[i] <= '9' {
				digitCount++
			}
		}
		if digitCount > pluggyFlexStringMaxDigits {
			*s = pluggyFlexString(trimmed)
			return nil
		}
		value, ok := new(big.Rat).SetString(trimmed)
		if !ok {
			return errPluggyTransactionInvalid
		}
		if value.IsInt() {
			*s = pluggyFlexString(value.Num().String())
		} else {
			*s = pluggyFlexString(trimmed)
		}
		return nil
	}
	return errPluggyTransactionInvalid
}

// pluggyFlexIntMax bounds installment counts: an installment number or
// total outside 0..9999 is not a plausible Pluggy value, so it is a
// decode error rather than a stored number.
const pluggyFlexIntMax = 9999

// pluggyFlexInt decodes a JSON integer (or an integral JSON number, or a
// decimal string) into an int, accepting only values in
// 0..pluggyFlexIntMax. Installment counts are integers in Pluggy's
// payload; the leniency only covers equivalent spellings of the same
// integer. Anything else is a decode error
// (errPluggyTransactionInvalid): negative values, a leading '+' in a
// string spelling ("+3"), values above pluggyFlexIntMax, non-integral
// numbers, and magnitudes that overflow int64 or would saturate a
// float64. The numeric branch checks the exact rational value with
// big.Rat instead of converting through a float64 or an int, so an
// out-of-range or saturated literal is rejected, never wrapped or
// clamped into range.
type pluggyFlexInt int

func (n *pluggyFlexInt) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		*n = 0
		return nil
	}
	trimmed := strings.TrimSpace(string(data))
	if strings.HasPrefix(trimmed, "\"") {
		var text string
		if err := json.Unmarshal(data, &text); err != nil {
			return errPluggyTransactionInvalid
		}
		text = strings.TrimSpace(text)
		if text == "" {
			return errPluggyTransactionInvalid
		}
		// Digits only: no sign (so "+3" and "-1" are rejected), no
		// decimal point, no exponent.
		for i := 0; i < len(text); i++ {
			if text[i] < '0' || text[i] > '9' {
				return errPluggyTransactionInvalid
			}
		}
		value, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return errPluggyTransactionInvalid
		}
		if value < 0 || value > pluggyFlexIntMax {
			return errPluggyTransactionInvalid
		}
		*n = pluggyFlexInt(value)
		return nil
	}
	if value, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
		if value < 0 || value > pluggyFlexIntMax {
			return errPluggyTransactionInvalid
		}
		*n = pluggyFlexInt(value)
		return nil
	} else if errors.Is(err, strconv.ErrRange) {
		return errPluggyTransactionInvalid
	}
	// Integral float spellings ("3.0", "1e2"): accept only an exact
	// integer inside the range, checked on the rational value.
	value, ok := new(big.Rat).SetString(trimmed)
	if !ok || !value.IsInt() {
		return errPluggyTransactionInvalid
	}
	numerator := value.Num()
	if numerator.Sign() < 0 || numerator.Cmp(big.NewInt(pluggyFlexIntMax)) > 0 {
		return errPluggyTransactionInvalid
	}
	*n = pluggyFlexInt(numerator.Int64())
	return nil
}

func pluggyFlexIntPtr(value *pluggyFlexInt) *int {
	if value == nil {
		return nil
	}
	integer := int(*value)
	return &integer
}

func nullableInt(value *int) any {
	if value == nil {
		return nil
	}
	return *value
}

// pluggyTxDocumentNumber is the {type, value} pair Pluggy sends inside
// paymentData.payer/receiver. It is decoded only so the value can be
// classified in memory by classifyOwnTransfer; it is never stored.
type pluggyTxDocumentNumber struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

type pluggyTxPaymentParty struct {
	DocumentNumber *pluggyTxDocumentNumber `json:"documentNumber"`
}

type pluggyTxPaymentData struct {
	PaymentMethod string                `json:"paymentMethod"`
	Payer         *pluggyTxPaymentParty `json:"payer"`
	Receiver      *pluggyTxPaymentParty `json:"receiver"`
}

// pluggyTxCreditCardMetadata is the subset of a card transaction's
// creditCardMetadata the sync stores. PurchaseDate is an ISO UTC
// timestamp (converted to BRT while mapping); BillPostDate (YYYY-MM-DD)
// and BillForecastDate (YYYY-MM) are stored as sent.
type pluggyTxCreditCardMetadata struct {
	PurchaseDate      string           `json:"purchaseDate"`
	BillPostDate      string           `json:"billPostDate"`
	BillForecastDate  string           `json:"billForecastDate"`
	InstallmentNumber *pluggyFlexInt   `json:"installmentNumber"`
	TotalInstallments *pluggyFlexInt   `json:"totalInstallments"`
	PayeeMCC          pluggyFlexString `json:"payeeMCC"`
	BillID            pluggyFlexString `json:"billId"`
}

// pluggyTransactionPayload is the subset of Pluggy's transaction object
// the mapping stores. Plain strings: a JSON null decodes to "". Amount
// is a pointer so an absent or null amount (the column is NOT NULL) can
// be rejected instead of silently storing 0; a non-numeric amount fails
// the decode. The payload's own accountId is intentionally not decoded:
// the accountID argument to mapPluggyTransaction is authoritative.
type pluggyTransactionPayload struct {
	ID                      string                      `json:"id"`
	Date                    string                      `json:"date"`
	Description             string                      `json:"description"`
	DescriptionRaw          string                      `json:"descriptionRaw"`
	CurrencyCode            string                      `json:"currencyCode"`
	Amount                  *float64                    `json:"amount"`
	AmountInAccountCurrency *float64                    `json:"amountInAccountCurrency"`
	Category                string                      `json:"category"`
	CategoryID              pluggyFlexString            `json:"categoryId"`
	Status                  string                      `json:"status"`
	Type                    string                      `json:"type"`
	OperationType           string                      `json:"operationType"`
	PaymentData             *pluggyTxPaymentData        `json:"paymentData"`
	CreditCardMetadata      *pluggyTxCreditCardMetadata `json:"creditCardMetadata"`
	UpdatedAt               string                      `json:"updatedAt"`
}

// pluggyTxDateBRT converts an ISO UTC timestamp to the BRT calendar day
// (YYYY-MM-DD) it falls on, using snapshotLocation (a fixed UTC-3 zone).
// Pluggy sends date-only rows as T03:00:00.000Z, which is BRT midnight
// and therefore the same calendar day; 02:59:59Z is still the previous
// BRT day. Fractional seconds are accepted with or without. The second
// result is false when value cannot be parsed; the caller reports that
// with the fixed errPluggyTransactionInvalid text and never the value.
func pluggyTxDateBRT(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", false
	}
	// RFC3339Nano also parses timestamps without fractional seconds, so
	// it is the only layout needed here.
	parsed, err := time.Parse(time.RFC3339Nano, trimmed)
	if err != nil {
		return "", false
	}
	return parsed.In(snapshotLocation).Format("2006-01-02"), true
}

// mapPluggyTransaction decodes one raw Pluggy transaction and maps it to
// a pluggyTransactionRow for accountID (the payload's own accountId is
// ignored). own is the set of the owner's document numbers (digits only)
// used solely to classify own_transfer in memory; runAt is the run stamp
// (UTC RFC3339, whole seconds) stored as synced_at — the caller owns the
// clock.
//
// ok is false, with a nil error, when the transaction has no id: such
// records are skipped and counted by the caller (owner decision D6) and
// never stored under the empty id. The id is checked before any other
// field is validated, so an id-less record is skipped even if its other
// fields are unusable.
//
// Any other problem — malformed JSON, a missing or non-numeric amount
// (the column is NOT NULL), an unparsable date or purchase_date —
// returns ok=false and errPluggyTransactionInvalid, a fixed-text error
// that never contains the raw JSON or any field value: a description can
// carry a CPF and paymentData carries documents.
//
// Descriptions are CPF-masked (see maskCPFLikeDigits) before storing;
// the original text is not kept anywhere. Amount, amountInAccountCurrency,
// type and status are stored as sent, with no sign flipping. Currency
// defaults to BRL when empty; every other text column stores an empty
// string for a JSON null; amount_account_currency and the installment
// counts bind NULL when absent; updated_at binds NULL when empty (see
// the upsert).
func mapPluggyTransaction(raw json.RawMessage, accountID string, own map[string]struct{}, runAt string) (row pluggyTransactionRow, ok bool, err error) {
	var idOnly struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &idOnly); err != nil {
		return pluggyTransactionRow{}, false, errPluggyTransactionInvalid
	}
	if strings.TrimSpace(idOnly.ID) == "" {
		return pluggyTransactionRow{}, false, nil
	}

	var payload pluggyTransactionPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return pluggyTransactionRow{}, false, errPluggyTransactionInvalid
	}
	if payload.Amount == nil {
		return pluggyTransactionRow{}, false, errPluggyTransactionInvalid
	}

	date, dateOK := pluggyTxDateBRT(payload.Date)
	if !dateOK {
		return pluggyTransactionRow{}, false, errPluggyTransactionInvalid
	}

	purchaseDate := ""
	billPostDate := ""
	billForecastMonth := ""
	billID := ""
	payeeMCC := ""
	var installmentNumber, totalInstallments *int
	if payload.CreditCardMetadata != nil {
		meta := payload.CreditCardMetadata
		if strings.TrimSpace(meta.PurchaseDate) != "" {
			converted, purchaseOK := pluggyTxDateBRT(meta.PurchaseDate)
			if !purchaseOK {
				return pluggyTransactionRow{}, false, errPluggyTransactionInvalid
			}
			purchaseDate = converted
		}
		billPostDate = meta.BillPostDate
		billForecastMonth = meta.BillForecastDate
		billID = string(meta.BillID)
		payeeMCC = string(meta.PayeeMCC)
		installmentNumber = pluggyFlexIntPtr(meta.InstallmentNumber)
		totalInstallments = pluggyFlexIntPtr(meta.TotalInstallments)
	}

	// Counterparty documents are read into local variables only. They go
	// to classifyOwnTransfer and nowhere else: not into the row, not into
	// any error (all errors above and below are fixed text).
	payerDoc := ""
	receiverDoc := ""
	paymentMethod := ""
	if payload.PaymentData != nil {
		paymentMethod = payload.PaymentData.PaymentMethod
		if payload.PaymentData.Payer != nil && payload.PaymentData.Payer.DocumentNumber != nil {
			payerDoc = payload.PaymentData.Payer.DocumentNumber.Value
		}
		if payload.PaymentData.Receiver != nil && payload.PaymentData.Receiver.DocumentNumber != nil {
			receiverDoc = payload.PaymentData.Receiver.DocumentNumber.Value
		}
	}

	ownTransfer := 0
	ownKnown := true
	switch classifyOwnTransfer(payload.Type, payerDoc, receiverDoc, own) {
	case ownTransferOwn:
		ownTransfer = 1
	case ownTransferUnknown:
		// Empty own set: the stored value must be left untouched. The
		// row carries ownTransferKnown=false so the upsert omits
		// own_transfer from its ON CONFLICT clause; a new row still
		// inserts with the 0 bound here.
		ownKnown = false
	}

	return pluggyTransactionRow{
		ID:                    payload.ID,
		AccountID:             accountID,
		Date:                  date,
		PurchaseDate:          purchaseDate,
		BillPostDate:          billPostDate,
		BillForecastMonth:     billForecastMonth,
		Description:           maskCPFLikeDigits(payload.Description),
		DescriptionRaw:        maskCPFLikeDigits(payload.DescriptionRaw),
		Amount:                *payload.Amount,
		AmountAccountCurrency: payload.AmountInAccountCurrency,
		Currency:              defaultString(payload.CurrencyCode, "BRL"),
		Type:                  payload.Type,
		Status:                payload.Status,
		PluggyCategory:        payload.Category,
		PluggyCategoryID:      string(payload.CategoryID),
		InstallmentNumber:     installmentNumber,
		TotalInstallments:     totalInstallments,
		BillID:                billID,
		OwnTransfer:           ownTransfer,
		PaymentMethod:         paymentMethod,
		PayeeMCC:              payeeMCC,
		OperationType:         payload.OperationType,
		UpdatedAt:             payload.UpdatedAt,
		SyncedAt:              runAt,
		ownTransferKnown:      ownKnown,
	}, true, nil
}

// pluggyTransactionInsertColumns lists every transactions column the
// upsert binds, in insertArgs order. pluggyTransactionUpdateAssignments
// lists every assignment of the ON CONFLICT clause, in the same column
// order. Both upsert statements are built from these two lists by
// buildPluggyTransactionUpsertSQL, so they cannot drift apart: the only
// difference between the variants is own_transfer. The known variant
// always writes own_transfer; the keep-own variant omits its assignment,
// so an existing row keeps its stored own_transfer while a new row still
// inserts the bound value (0) for it. The keep-own variant is used
// exactly when the own set was empty.
var pluggyTransactionInsertColumns = []string{
	"id", "account_id", "date", "purchase_date", "bill_post_date",
	"bill_forecast_month", "description", "description_raw", "amount",
	"amount_account_currency", "currency", "type", "status",
	"pluggy_category", "pluggy_category_id", "installment_number",
	"total_installments", "bill_id", "own_transfer", "payment_method",
	"payee_mcc", "operation_type", "updated_at", "synced_at",
}

var pluggyTransactionUpdateAssignments = []string{
	"account_id = excluded.account_id",
	"date = excluded.date",
	"purchase_date = excluded.purchase_date",
	"bill_post_date = excluded.bill_post_date",
	"bill_forecast_month = excluded.bill_forecast_month",
	"description = excluded.description",
	"description_raw = excluded.description_raw",
	"amount = excluded.amount",
	"amount_account_currency = excluded.amount_account_currency",
	"currency = excluded.currency",
	"type = excluded.type",
	"status = excluded.status",
	"pluggy_category = excluded.pluggy_category",
	"pluggy_category_id = excluded.pluggy_category_id",
	"installment_number = excluded.installment_number",
	"total_installments = excluded.total_installments",
	"bill_id = excluded.bill_id",
	"own_transfer = excluded.own_transfer",
	"payment_method = excluded.payment_method",
	"payee_mcc = excluded.payee_mcc",
	"operation_type = excluded.operation_type",
	"updated_at = excluded.updated_at",
	"synced_at = excluded.synced_at",
}

func buildPluggyTransactionUpsertSQL(includeOwnTransfer bool) string {
	assignments := make([]string, 0, len(pluggyTransactionUpdateAssignments))
	for _, assignment := range pluggyTransactionUpdateAssignments {
		if !includeOwnTransfer && assignment == "own_transfer = excluded.own_transfer" {
			continue
		}
		assignments = append(assignments, assignment)
	}
	placeholders := strings.Repeat("?, ", len(pluggyTransactionInsertColumns)-1) + "?"
	return "INSERT INTO transactions(" + strings.Join(pluggyTransactionInsertColumns, ", ") +
		") VALUES (" + placeholders + ") ON CONFLICT(id) DO UPDATE SET " +
		strings.Join(assignments, ", ")
}

var pluggyTransactionUpsertKnownSQL = buildPluggyTransactionUpsertSQL(true)
var pluggyTransactionUpsertKeepOwnSQL = buildPluggyTransactionUpsertSQL(false)

// insertArgs binds one row in the column order of the upsert statements.
// Text columns bind plain strings (an empty string for absent/null,
// never an explicit NULL), except updated_at, which binds NULL when
// empty. Nullable numerics bind NULL when Pluggy sent none.
func (r pluggyTransactionRow) insertArgs() []any {
	return []any{
		r.ID,
		r.AccountID,
		r.Date,
		r.PurchaseDate,
		r.BillPostDate,
		r.BillForecastMonth,
		r.Description,
		r.DescriptionRaw,
		r.Amount,
		nullableFloat(r.AmountAccountCurrency),
		r.Currency,
		r.Type,
		r.Status,
		r.PluggyCategory,
		r.PluggyCategoryID,
		nullableInt(r.InstallmentNumber),
		nullableInt(r.TotalInstallments),
		r.BillID,
		r.OwnTransfer,
		r.PaymentMethod,
		r.PayeeMCC,
		r.OperationType,
		nullIfEmpty(r.UpdatedAt),
		r.SyncedAt,
	}
}

// upsertPluggyTransactions maps every raw transaction for accountID and
// upserts the mapped rows through ex, returning how many records were
// skipped for having no id. It begins and commits no transaction: ex may
// be a *sql.DB or a caller-owned *sql.Tx (see pluggyExecer), and the
// caller owns the surrounding commit/rollback.
//
// All records are mapped before anything is written, so a decode failure
// writes nothing. The returned count is the id-less records seen up to
// the failure on a decode error, and the total id-less count once
// mapping succeeded. A decode failure returns errPluggyTransactionInvalid
// (fixed text, see mapPluggyTransaction); a database failure returns
// errPluggyTransactionsUpsert (fixed text, driver error never wrapped).
//
// The upsert is INSERT ... ON CONFLICT(id) DO UPDATE over every mapped
// column (account_id included), so re-running it leaves the row count
// unchanged. Nothing is ever deleted here. When the own set is empty the
// classifier returns unknown for every record and the KeepOwn statement
// leaves any stored own_transfer untouched (new rows get 0).
func upsertPluggyTransactions(ctx context.Context, ex pluggyExecer, accountID string, raws []json.RawMessage, own map[string]struct{}, runAt string) (skippedNoID int, err error) {
	rows := make([]pluggyTransactionRow, 0, len(raws))
	for _, raw := range raws {
		row, ok, mapErr := mapPluggyTransaction(raw, accountID, own, runAt)
		if mapErr != nil {
			return skippedNoID, mapErr
		}
		if !ok {
			skippedNoID++
			continue
		}
		rows = append(rows, row)
	}
	for _, row := range rows {
		query := pluggyTransactionUpsertKnownSQL
		if !row.ownTransferKnown {
			query = pluggyTransactionUpsertKeepOwnSQL
		}
		if _, err := ex.ExecContext(ctx, query, row.insertArgs()...); err != nil {
			// The sentinel only: never wrap the underlying driver
			// error or any bound value.
			return skippedNoID, errPluggyTransactionsUpsert
		}
	}
	return skippedNoID, nil
}

// maskCPFLikeDigits replaces every CPF-like digit sequence in s with a
// mask, for storing Pluggy descriptions that can carry a CPF in PIX text
// (owner decision D5). A match is 11 digits in groups of 3-3-3-2 where
// each gap between groups is empty or exactly one of '.', '-' or ' '
// (a single space), and no digit sits directly before or after the
// match. A match that had any separator becomes "***.***.***-**"; a bare
// 11-digit run (an unformatted CPF, or an 11-digit phone number: an
// accepted false positive) becomes "***********".
//
// Everything else is preserved byte for byte: partly masked values such
// as "***.123.456-**" contain no match (their digit groups are the wrong
// size), formatted or bare 14-digit CNPJs and digit runs of 10 or 12+
// digits never match (a digit before or after disqualifies the run), and
// a boleto line presented as one long digit run never matches for the
// same reason. The separator between two matches is never consumed —
// only gaps inside a match are — so two CPFs separated by a single
// character (space, ',', ';', '/', ...) are both masked.
//
// What is NOT masked, besides the cases above: a gap spelled with a
// non-breaking space or a tab instead of an ASCII space, '.' or '-';
// digits that are not ASCII digits (full-width digits, Arabic-Indic
// digits, and so on); partly masked values such as "***.123.456-**" or
// "111.111.111-**"; and any 11-digit sequence with a digit directly
// before or after it. What IS masked, even when embedded in other
// digits-and-separators text: any sequence satisfying the grammar above
// at a non-digit boundary, letters included — for example
// "9.111.111.111-11" becomes "9.***.***.***-**" (the leading "9." stays)
// and "a111.111.111-11b" becomes "a***.***.***-**b". Callers (in
// particular the PR 13 privacy test) must not assume coverage beyond
// this grammar.
//
// The scan is byte-wise, which is safe here: digits and separators are
// ASCII, and every other byte (including UTF-8 continuation bytes) is
// copied unchanged. A hand scanner is used instead of a regexp because
// RE2 has no lookaround for the no-digit-before/after rule, and because
// a failed attempt advances one byte: a run like "9111.111.111-11" is
// rejected at its first digit and then cannot restart mid-run (the
// preceding-byte check), so it stays intact. Masking is idempotent: a
// masked value contains no 11-digit sequence at all.
func maskCPFLikeDigits(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if isASCIIDigit(s[i]) && (i == 0 || !isASCIIDigit(s[i-1])) {
			if end, hasSeparator, matched := matchCPFLikeAt(s, i); matched {
				if hasSeparator {
					b.WriteString("***.***.***-**")
				} else {
					b.WriteString("***********")
				}
				i = end
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func isASCIIDigit(c byte) bool {
	return c >= '0' && c <= '9'
}

func isCPFLikeSeparator(c byte) bool {
	return c == '.' || c == '-' || c == ' '
}

// matchCPFLikeAt reports whether a CPF-like sequence starts at s[start]
// (s[start] must be a digit), returning the offset just past it and
// whether any group gap carried a separator. The parse is deterministic:
// after each 3-digit group (2 for the last) the next byte is either a
// digit (empty gap), one allowed separator (consumed as the gap), or
// anything else, which makes the next group fail. A digit directly after
// the final group rejects the match, so 12+ digit runs never match.
func matchCPFLikeAt(s string, start int) (end int, hasSeparator bool, ok bool) {
	pos := start
	groups := [...]int{3, 3, 3, 2}
	for group, digits := range groups {
		for k := 0; k < digits; k++ {
			if pos >= len(s) || !isASCIIDigit(s[pos]) {
				return 0, false, false
			}
			pos++
		}
		if group < len(groups)-1 && pos < len(s) && isCPFLikeSeparator(s[pos]) {
			hasSeparator = true
			pos++
		}
	}
	if pos < len(s) && isASCIIDigit(s[pos]) {
		return 0, false, false
	}
	return pos, hasSeparator, true
}
