package testfixture

import "unicode/utf8"

// NameLengthMax is the longest text, in characters, that a name-length entry may have. It
// is the length a ticker keeps after its name is cut.
const NameLengthMax = 40

// HiddenText is a text that must not reach the output. Note says which rule it tests.
type HiddenText struct {
	Text string
	Note string
}

// IsNameLength reports whether an entry's text is short enough to be a name-length entry.
func (h HiddenText) IsNameLength() bool {
	return utf8.RuneCountInString(h.Text) <= NameLengthMax
}

// PhoneHidden lists single phone numbers that must be hidden, each alone and in a sentence.
var PhoneHidden = []HiddenText{
	{"+55 (11) 90000-0000", "plus, country code, bracketed area code, dash"},
	{"55 11 90000-0000", "country code without a plus"},
	{"5511900000000", "country code and nine digits with no separators"},
	{"551190000000", "country code and eight digits with no separators"},
	{"(11) 90000-0000", "bracketed area code and nine digits"},
	{"(11) 9000-0000", "bracketed area code and eight digits"},
	{"(55) 11 9 0000 0000", "country code in brackets, then nine digits in uneven groups"},
	{"+55.11.90000.0000", "dots as separators"},
	{"+55 11 900 000 000", "spaces in groups of three"},
	{"(11) 900 000 000", "bracketed area code, nine digits in groups of three"},
	{"(11) 2012-1130", "digits that are not a date: two groups, not three"},
	{"(12) 2030-13-45", "date-shaped digits with a month of 13"},
	{"(12) 2030-02-29", "date-shaped digits with a day that a non-leap year does not have"},
	{"(12) 1899-01-01", "date-shaped digits with a year before 1900"},
	{"(12) 2100-01-01", "date-shaped digits with a year after 2099"},
	{"(11) 9000\u200B-0000", "invisible character inside the number"},
	{"(11) \uFF19\uFF10\uFF10\uFF10-\uFF10\uFF10\uFF10\uFF10", "full-width digits"},
	{"(11)\u00A090000-0000", "no-break space after a bracketed area code"},
	{"+55\u202F11\u205F900000000", "narrow no-break space and medium mathematical space"},
	{"55\u3000119000-0000", "ideographic space after the country code"},
	{"(11)\u1680900000000", "ogham space before nine digits"},
	{"+55\u2000 11\u2003 90000-0000", "en quad and em space mixed with normal spaces"},
	{"(11)\u200A90000\u200A0000", "hair space inside the number"},
}

// PhoneNearMisses lists texts that must stay exactly as written in a description.
var PhoneNearMisses = []HiddenText{
	{"03/12", "installment"},
	{"03/12/2026", "short date with a year"},
	{"(12) 2030-01-15", "bracketed area code followed by a valid date, year first"},
	{"(12) 15-01-2030", "bracketed area code followed by a valid date, year last"},
	{"(12) 2032-02-29", "bracketed area code followed by a valid leap day"},
	{"pedido 5512345678", "order number with 55 in front and six digits after"},
	{"pedido 5512345678 03/12", "order number and an installment"},
	{"pedido 155 11 9000 0000", "digits that touch the 55 at its front"},
	{"(11) 1234-567", "seven digits"},
	{"(11) 1234567890", "ten digits after the area code"},
	{"11 98888 7777", "area code without brackets or country code"},
	{"90000-0000", "nine digits with no area code"},
	{"(11) 9000 03/12", "an installment never supplies digits"},
	{"(11) 90000-00001", "ten digits after the area code"},
}
