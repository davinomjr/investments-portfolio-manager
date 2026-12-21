package services

import "investments-portfolio-manager/backend/internal/testfixture"

// cfPropClassName is a classifier class name. cfPropClassNameNone is the empty name
// the classifier returns for an unknown or empty category id.
type cfPropClassName string

const (
	cfPropClassNameNone           cfPropClassName = ""
	cfPropClassSpending           cfPropClassName = "spending"
	cfPropClassIncome             cfPropClassName = "income"
	cfPropClassCardPayment        cfPropClassName = "card_payment"
	cfPropClassInvestmentTax      cfPropClassName = "investment_tax"
	cfPropClassInvestmentIncome   cfPropClassName = "investment_income"
	cfPropClassAutomaticSweep     cfPropClassName = "automatic_sweep"
	cfPropClassInvestmentMove     cfPropClassName = "investment_move"
	cfPropClassExchange           cfPropClassName = "exchange"
	cfPropClassGenericTransfer    cfPropClassName = "generic_transfer"
	cfPropClassCashTransfer       cfPropClassName = "cash_transfer"
	cfPropClassSamePersonTransfer cfPropClassName = "same_person_transfer"
)

// cfPropCase is one classifier input from the exhaustive enumeration. ClassName is
// the mapped class, or cfPropClassNameNone when the category id is unknown or empty.
type cfPropCase struct {
	In                  cashflowInput
	ClassName           cfPropClassName
	MarkerInDescription bool
}

const (
	cfPropToday     = "2026-12-20"
	cfPropRowID     = "cfprop-row"
	cfPropAccountID = "cfprop-account"
	cfPropUnknownID = "cfprop-unknown"
	cfPropMarker    = "aplicacao liquidez"
)

type cfPropClassID struct {
	ID    string
	Class cfPropClassName
}

type cfPropWhen struct {
	Status, Date string
}

type cfPropAmount struct {
	Amount float64
	BRL    *float64
}

type cfPropDescription struct {
	Text   string
	Marker bool
}

var cfPropSeedClasses = []cashflowClassEntry{
	{Class: string(cfPropClassSpending), Category: "Groceries"},
	{Class: string(cfPropClassIncome), Category: "Bonus"},
	{Class: string(cfPropClassCardPayment)},
	{Class: string(cfPropClassInvestmentTax)},
	{Class: string(cfPropClassInvestmentIncome)},
	{Class: string(cfPropClassAutomaticSweep)},
	{Class: string(cfPropClassInvestmentMove)},
	{Class: string(cfPropClassExchange)},
	{Class: string(cfPropClassGenericTransfer)},
	{Class: string(cfPropClassCashTransfer)},
	{Class: string(cfPropClassSamePersonTransfer)},
}

var cfPropWhens = []cfPropWhen{
	{Status: "POSTED", Date: "2026-12-10"},
	{Status: "POSTED", Date: "2026-12-28"},
	{Status: "PENDING", Date: "2026-12-10"},
	{Status: "PENDING", Date: "2026-12-20"},
	{Status: "PENDING", Date: "2026-12-28"},
}

var cfPropSources = []string{"", "salary", "rsu", "other_income", "own_connected", "own_elsewhere"}

var cfPropDescriptions = []cfPropDescription{
	{Text: testfixture.Description("cashflow row")},
	{Text: testfixture.Description("Aplicação Liquidez"), Marker: true},
}

// The whitespace-only set is a configured marker that matches nothing; it must behave like no marker.
var cfPropMarkerSets = [][]string{nil, {cfPropMarker}, {" "}}

// cfPropClasses returns the seed class map keyed by cfPropID.
func cfPropClasses() map[string]cashflowClassEntry {
	classes := make(map[string]cashflowClassEntry, len(cfPropSeedClasses))
	for _, seed := range cfPropSeedClasses {
		classes[cfPropID(seed.Class)] = seed
	}
	return classes
}

func cfPropID(class string) string {
	return "cfprop-" + class
}

// cfPropClassIDs lists every category id the enumeration uses: one per seed class,
// an id absent from the map, and the empty id.
func cfPropClassIDs() []cfPropClassID {
	ids := make([]cfPropClassID, 0, len(cfPropSeedClasses)+2)
	for _, seed := range cfPropSeedClasses {
		ids = append(ids, cfPropClassID{ID: cfPropID(seed.Class), Class: cfPropClassName(seed.Class)})
	}
	return append(ids, cfPropClassID{ID: cfPropUnknownID, Class: cfPropClassNameNone}, cfPropClassID{ID: "", Class: cfPropClassNameNone})
}

// cfPropAmounts returns the domestic and foreign shapes with the stored sign applied.
func cfPropAmounts(negative bool) []cfPropAmount {
	sign := 1.0
	if negative {
		sign = -1.0
	}
	brl := sign * 101.50
	return []cfPropAmount{
		{Amount: sign * 100.00},
		{Amount: sign * 20.00, BRL: &brl},
	}
}

// cfPropOverrides returns nil, then every combination of the set override fields.
// The pointers are shared across cases, which is safe because the classifier never writes them.
func cfPropOverrides() []*cashflowOverride {
	categories := []string{"", "Groceries"}
	offsets := []*int{nil, cfPropIntPtr(-1), cfPropIntPtr(0), cfPropIntPtr(1)}
	kinds := []*string{nil, cfPropStrPtr("spending"), cfPropStrPtr("income"), cfPropStrPtr("move"), cfPropStrPtr("investment_income")}
	reviewed := []*bool{nil, cfPropBoolPtr(true)}

	overrides := []*cashflowOverride{nil}
	for _, category := range categories {
		for _, offset := range offsets {
			for _, kind := range kinds {
				for _, rev := range reviewed {
					overrides = append(overrides, &cashflowOverride{Category: category, MonthOffset: offset, Kind: kind, Reviewed: rev})
				}
			}
		}
	}
	return overrides
}

func cfPropIntPtr(v int) *int       { return &v }
func cfPropStrPtr(v string) *string { return &v }
func cfPropBoolPtr(v bool) *bool    { return &v }

// cfPropForEach visits the full product of the input dimensions in a fixed order.
// Stored sign follows the bank and card convention: a bank debit and a card credit
// are negative, a bank credit and a card debit are positive.
func cfPropForEach(visit func(c cfPropCase)) {
	classes := cfPropClasses()
	ids := cfPropClassIDs()
	overrides := cfPropOverrides()

	for _, accountType := range []string{"BANK", "CREDIT"} {
		for _, rowType := range []string{"DEBIT", "CREDIT"} {
			negative := (accountType == "BANK") == (rowType == "DEBIT")
			amounts := cfPropAmounts(negative)
			for _, amount := range amounts {
				for _, when := range cfPropWhens {
					for _, id := range ids {
						for _, source := range cfPropSources {
							for _, own := range []bool{false, true} {
								for _, desc := range cfPropDescriptions {
									for _, markers := range cfPropMarkerSets {
										for _, override := range overrides {
											visit(cfPropCase{
												In: cashflowInput{
													Row: cashflowRow{
														ID:                    cfPropRowID,
														AccountID:             cfPropAccountID,
														Date:                  when.Date,
														Description:           desc.Text,
														Type:                  rowType,
														Status:                when.Status,
														PluggyCategoryID:      id.ID,
														SourceClass:           source,
														Amount:                amount.Amount,
														AmountAccountCurrency: amount.BRL,
														OwnTransfer:           own,
													},
													AccountType: accountType,
													Override:    override,
													Classes:     classes,
													Markers:     markers,
													Today:       cfPropToday,
												},
												ClassName:           id.Class,
												MarkerInDescription: desc.Marker,
											})
										}
									}
								}
							}
						}
					}
				}
			}
		}
	}
}
