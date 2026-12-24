package services

// defaultCurrency is what an empty stored currency reads as. The sync stores a missing currency as empty.
const defaultCurrency = "BRL"

// currencyOrDefault is the stored currency, or defaultCurrency when Pluggy sent none.
func currencyOrDefault(stored string) string {
	if stored == "" {
		return defaultCurrency
	}
	return stored
}
