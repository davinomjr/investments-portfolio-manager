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

// errPluggyTransactionsUpsert is a DB write failure. The driver error is never
// wrapped: it could carry bound values, which must not reach job details. Use
// errors.Is to tell it apart from a decode failure.
var errPluggyTransactionsUpsert = errors.New("transactions upsert failed")

// errPluggyTransactionInvalid is the only text a bad record produces. A record
// carries personal data (descriptions, paymentData documents), so the message
// never includes raw JSON, a field value, or an encoding/json or time error.
var errPluggyTransactionInvalid = errors.New("pluggy transaction invalid")

// pluggyExecer is what the upsert needs: *sql.DB or *sql.Tx. The upsert never
// begins or commits a transaction. Callers keep it in the per-account transaction
// with the PENDING delete and history_complete_at.
type pluggyExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// pluggyTransactionRow is one mapped transaction, ready to bind. Amount, type and
// status are stored as Pluggy sent them: bank DEBIT is negative, card DEBIT is
// positive, and the sign is never flipped. Date and PurchaseDate are BRT days.
// There is no payer or receiver document field: documents exist only as locals
// in mapPluggyTransaction and are never stored, logged or put in an error.
type pluggyTransactionRow struct {
	// ownTransferKnown is false when the own set was empty: the upsert then keeps
	// the stored own_transfer, and a new row still gets 0.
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

// pluggyFlexString decodes a JSON string or number into a string. null gives "".
// Bool, object and array are decode errors; strings are space-trimmed.
// An integral number with no exponent and at most 18 digits becomes its integer
// ("5411.0" -> "5411"). Other numeric literals stay exactly as written, and
// nothing goes through float64.
type pluggyFlexString string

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
		// Check syntax only: json.Number keeps the text, so 1e999999 is never expanded.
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

// Installment numbers and totals above this are decode errors, not stored values.
const pluggyFlexIntMax = 9999

// pluggyFlexInt decodes a JSON integer, integral number or decimal string in
// 0..pluggyFlexIntMax. Negatives, a leading '+', non-integral values and overflow
// are decode errors. The range check uses the exact big.Rat value, never float64,
// so a saturated literal is rejected instead of clamped.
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
		// Digits only: "+3", "-1", decimal points and exponents are rejected.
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
	// Integral spellings ("3.0", "1e2") pass only if the exact rational is in range.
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

// The {type, value} document in paymentData.payer/receiver. It is decoded only for
// classifyOwnTransfer and is never stored.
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

// Subset of creditCardMetadata that is stored. PurchaseDate is ISO UTC and is
// converted to BRT while mapping; the bill dates are stored as sent.
type pluggyTxCreditCardMetadata struct {
	PurchaseDate      string           `json:"purchaseDate"`
	BillPostDate      string           `json:"billPostDate"`
	BillForecastDate  string           `json:"billForecastDate"`
	InstallmentNumber *pluggyFlexInt   `json:"installmentNumber"`
	TotalInstallments *pluggyFlexInt   `json:"totalInstallments"`
	PayeeMCC          pluggyFlexString `json:"payeeMCC"`
	BillID            pluggyFlexString `json:"billId"`
}

// Subset of Pluggy's transaction object that is stored. Strings are plain: null is "".
// Amount is a pointer, so an absent or null amount (NOT NULL column) is rejected,
// not stored as 0. The payload accountId is ignored; accountID is authoritative.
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

// pluggyTxDateBRT returns the BRT calendar day (YYYY-MM-DD) of an ISO UTC value,
// using the fixed UTC-3 snapshotLocation. T03:00:00Z is BRT midnight (same day);
// 02:59:59Z is still the previous day. The bool is false on a parse failure, and
// the caller reports the fixed error text, never the value.
func pluggyTxDateBRT(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", false
	}
	// RFC3339Nano also accepts timestamps without fractional seconds.
	parsed, err := time.Parse(time.RFC3339Nano, trimmed)
	if err != nil {
		return "", false
	}
	return parsed.In(snapshotLocation).Format("2006-01-02"), true
}

// mapPluggyTransaction decodes one raw transaction into a row for accountID; the
// payload accountId is ignored, and own (digits only) only classifies own_transfer.
// ok=false with a nil error means no id: skipped, never stored under "". The id is
// checked first, so such a record is skipped even when its other fields are bad.
// Other failures return errPluggyTransactionInvalid, never raw JSON or a field value.
// Descriptions are PII-masked (see maskDescriptionPII) before storing.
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

	// Counterparty documents stay in these locals: they go only to classifyOwnTransfer,
	// never to the row or to an error.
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
		// Empty own set: ownTransferKnown=false drops own_transfer from ON CONFLICT,
		// so the stored value stays. A new row still inserts the 0 bound here.
		ownKnown = false
	}

	return pluggyTransactionRow{
		ID:                    payload.ID,
		AccountID:             accountID,
		Date:                  date,
		PurchaseDate:          purchaseDate,
		BillPostDate:          billPostDate,
		BillForecastMonth:     billForecastMonth,
		Description:           maskDescriptionPII(payload.Description),
		DescriptionRaw:        maskDescriptionPII(payload.DescriptionRaw),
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

// pluggyTransactionInsertColumns and pluggyTransactionUpdateAssignments list the upsert
// columns in insertArgs order; buildPluggyTransactionUpsertSQL builds both statements
// from them. The variants differ only in own_transfer: the keep-own statement omits it
// and is used exactly when the own set was empty.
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

// insertArgs binds one row in the column order of the upsert statements. Text columns
// bind "" for absent or null, never NULL; updated_at is the exception and binds NULL
// when empty. Nullable numerics bind NULL when Pluggy sent none.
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

// upsertPluggyTransactions maps every raw transaction for accountID, then upserts the
// rows through ex (a *sql.DB or caller-owned *sql.Tx, see pluggyExecer). It begins and
// commits nothing and deletes nothing: the caller owns the transaction.
func upsertPluggyTransactions(ctx context.Context, ex pluggyExecer, accountID string, raws []json.RawMessage, own map[string]struct{}, runAt string) (skippedNoID int, err error) {
	// Everything is mapped before any write, so a decode failure writes nothing.
	// On a decode error the count covers records seen so far; otherwise the total.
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
			// Return the sentinel only: never wrap the driver error or a bound value.
			return skippedNoID, errPluggyTransactionsUpsert
		}
	}
	return skippedNoID, nil
}

// maskCPFLikeDigits replaces every CPF-like run in s with a mask. A match is 11 digits
// in 3-3-3-2 groups, each gap empty or one of '.', '-', ' ', with no digit directly
// before or after. Any separator gives "***.***.***-**"; a bare 11-digit run (an
// accepted false positive, such as an 11-digit phone) gives "***********".
func maskCPFLikeDigits(s string) string {
	// Not masked: NBSP or tab gaps, non-ASCII digits, partly masked values such as
	// "***.123.456-**", CNPJs, and any run with a digit directly before or after.
	// Masked even inside letters: "a111.111.111-11b" becomes "a***.***.***-**b".
	// Callers must not assume coverage beyond this grammar.

	// Two CPFs separated by one character ("111.111.111-11,222.222.222-22") are both
	// masked: the separator is never consumed. Bytes are scanned directly; non-ASCII
	// bytes copy through unchanged.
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

// matchCPFLikeAt reports whether a CPF-like run starts at s[start] (a digit), returning
// the offset past it and whether any gap had a separator. After each group the next
// byte is a digit (empty gap), one allowed separator, or anything else, which fails the
// match. A digit right after the last group also fails it, so 12+ digit runs never match.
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

// maskPaddedCPFRuns masks a zero-padded CPF: a maximal run of exactly 14
// ASCII digits that starts with "000" (a CPF padded to CNPJ length) becomes
// 14 asterisks, "**************". Owner decision, PR 14b, option A. It covers
// the whole run and nothing else.
//
// What is masked: a maximal digit run of exactly 14 digits whose first
// three digits are "000", including one embedded in other text (for
// example "12 34:56 00011111111111 NOME SOBRENOME").
//
// What is NOT masked: any other 14-digit run (a CNPJ-like run such as
// "11111111000111" stays as it is); a formatted CNPJ such as
// "11.111.111/0001-11"; runs of any other length (13, 15, 16 digits, and
// so on); and a 14-digit run starting with "000" that has a digit directly
// before or after it, because that run is part of a longer run.
//
// Not covered, by design: padded or lengthened shapes other than a bare
// 14-digit run starting with "000". That means 12, 13, 15 and 16-digit runs,
// separators inside the run ("000.111.111.111-11"), right padding
// ("11111111111000"), and full-width digits. They stay unmasked.
// Known false positive: a bare CNPJ whose 8-digit root starts with "000"
// (for example a bank's) is 14 digits starting with "000", so it is masked.
//
// The mask length is always 14 asterisks, so a padded run is replaced
// byte for byte with a run of the same length. Every other byte is copied
// unchanged, and masking is idempotent: asterisks are not digits, so a
// masked value contains no padded run. Runs of 11 digits are not touched
// here; maskCPFLikeDigits handles them (see maskDescriptionPII).
func maskPaddedCPFRuns(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if !isASCIIDigit(s[i]) {
			b.WriteByte(s[i])
			i++
			continue
		}
		end := i
		for end < len(s) && isASCIIDigit(s[end]) {
			end++
		}
		if end-i == paddedCPFRunLen && s[i:i+3] == "000" {
			b.WriteString("**************")
		} else {
			b.WriteString(s[i:end])
		}
		i = end
	}
	return b.String()
}

// paddedCPFRunLen is the length of a zero-padded CPF digit run (see
// maskPaddedCPFRuns): 11 CPF digits plus the 3-digit "000" padding.
const paddedCPFRunLen = 14

// maskDescriptionPII is what the mapper stores for description and
// description_raw. The padded pass runs first, so the 11-digit CPF pass
// never sees the digits of a padded run. The two passes are order-independent:
// neither creates digits, and each only touches digit runs bounded by
// non-digits (a padded run is a whole 14-digit run; a CPF match is a whole
// 11-digit run split by optional separators), so the two sets never overlap.
// See maskPaddedCPFRuns and maskCPFLikeDigits for what each one masks and
// what it leaves alone.
func maskDescriptionPII(s string) string {
	return maskCPFLikeDigits(maskPaddedCPFRuns(s))
}
