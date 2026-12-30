package connector

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// argForm is the accepted shape of one argument. Its parser is the form's own.
type argForm int

const (
	formMonth argForm = iota
	formDate
	formChoice
	formText
	formAmount
	formNext
)

const (
	monthLayout    = "2006-01"
	minYear        = 2000
	maxYear        = 2100
	maxTextLen     = 200
	maxAmountReais = 1_000_000_000
)

var (
	monthShape  = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}$`)
	dateShape   = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
	nextShape   = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	amountShape = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]{1,2})?$`)
)

// argument is one declared argument. def, if set, is the JSON value used when
// the client leaves the argument out or sends null.
type argument struct {
	name    string
	form    argForm
	choices []string
	def     json.RawMessage
}

// parseArgs checks a tools/call argument object against a tool's declaration.
// It returns the parsed values by name, or the fixed text to send back. The
// client's own text never goes into an error: a decoder's message would repeat it.
func parseArgs(tool string, decl []argument, raw json.RawMessage) (map[string]any, string) {
	var sent map[string]json.RawMessage
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &sent); err != nil {
			return nil, listText(tool, decl)
		}
	}
	for name := range sent {
		if !slices.ContainsFunc(decl, func(a argument) bool { return a.name == name }) {
			return nil, listText(tool, decl)
		}
	}
	values := make(map[string]any, len(decl))
	for _, a := range decl {
		v, ok := sent[a.name]
		if !ok || string(v) == "null" {
			if a.def == nil {
				continue
			}
			v = a.def
		}
		val, ok := a.parse(v)
		if !ok {
			return nil, fmt.Sprintf("argument %q must be %s", a.name, a.accepts())
		}
		values[a.name] = val
	}
	return values, ""
}

// listText is the answer for an argument object that names something the tool
// does not declare, or is not an object.
func listText(tool string, decl []argument) string {
	if len(decl) == 0 {
		return tool + " takes no arguments"
	}
	parts := make([]string, len(decl))
	for i, a := range decl {
		parts[i] = a.name + " (" + a.accepts() + ")"
	}
	return tool + " takes: " + strings.Join(parts, "; ")
}

// accepts names the accepted form in words, for errors and the schema.
func (a argument) accepts() string {
	switch a.form {
	case formMonth:
		return "a month as YYYY-MM, from 2000 to 2100"
	case formDate:
		return "a date as YYYY-MM-DD, in the years 2000 to 2100"
	case formChoice:
		return "one of: " + strings.Join(a.choices, ", ")
	case formText:
		return fmt.Sprintf("text of 1 to %d characters", maxTextLen)
	case formAmount:
		return fmt.Sprintf("an amount in reais as a JSON number with up to two decimals, at most %d", maxAmountReais)
	default:
		return fmt.Sprintf("a next value from an earlier result: letters, digits, - or _, up to %d characters", maxTextLen)
	}
}

// parse returns the Go value for a JSON value of the right form, or false.
// Amounts are kept in centavos so no float is ever used for money.
func (a argument) parse(raw json.RawMessage) (any, bool) {
	if a.form == formAmount {
		return parseAmount(raw)
	}
	if len(raw) == 0 || raw[0] != '"' {
		return nil, false
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, false
	}
	switch a.form {
	case formMonth:
		t, err := time.Parse(monthLayout, s)
		return s, err == nil && monthShape.MatchString(s) && t.Year() >= minYear && t.Year() <= maxYear
	case formDate:
		t, err := time.Parse(dateLayout, s)
		return s, err == nil && dateShape.MatchString(s) && t.Year() >= minYear && t.Year() <= maxYear
	case formChoice:
		return s, slices.Contains(a.choices, s)
	case formText:
		n := utf8.RuneCountInString(s)
		return s, n >= 1 && n <= maxTextLen
	default:
		return s, nextShape.MatchString(s) && len(s) <= maxTextLen
	}
}

// parseAmount takes a JSON number such as 150.9 or -5 and returns centavos.
// The shape is checked on the raw text, so 1e3 and 0.001 are refused.
func parseAmount(raw json.RawMessage) (any, bool) {
	if !amountShape.Match(raw) {
		return nil, false
	}
	s := string(raw)
	neg := strings.HasPrefix(s, "-")
	whole, frac, _ := strings.Cut(strings.TrimPrefix(s, "-"), ".")
	if len(whole) > 10 {
		return nil, false
	}
	w, _ := strconv.ParseInt(whole, 10, 64)
	if w > maxAmountReais {
		return nil, false
	}
	cents := w * 100
	if len(frac) >= 1 {
		cents += int64(frac[0]-'0') * 10
	}
	if len(frac) == 2 {
		cents += int64(frac[1] - '0')
	}
	if cents > maxAmountReais*100 {
		return nil, false
	}
	if neg {
		cents = -cents
	}
	return cents, true
}

// argsSchema is the input schema sent to clients, built from the declaration.
func argsSchema(decl []argument) map[string]any {
	props := make(map[string]any, len(decl))
	for _, a := range decl {
		p := map[string]any{"type": "string", "description": a.accepts()}
		if a.form == formAmount {
			p["type"] = "number"
		}
		if a.form == formChoice {
			p["enum"] = a.choices
		}
		if a.def != nil {
			p["default"] = a.def
		}
		props[a.name] = p
	}
	return map[string]any{"type": "object", "properties": props, "additionalProperties": false}
}
