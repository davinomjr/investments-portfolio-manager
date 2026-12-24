// Package piimask masks Brazilian tax-ID-like digit runs in transaction text. Services and
// the cash flow name check share it, so a typed name and a stored description are masked by the same rules.
package piimask

import "strings"

// Description applies both masks. The passes never touch the same digit run, so their order
// does not matter, and running it twice changes nothing.
func Description(s string) string {
	return CPFLikeDigits(PaddedCPFRuns(s))
}

// CPFLikeDigits replaces every CPF-like run in s with a mask. A match is 11 digits
// in 3-3-3-2 groups, each gap empty or one of '.', '-', ' ', with no digit directly
// before or after. Any separator gives "***.***.***-**"; a bare 11-digit run (an
// accepted false positive, such as an 11-digit phone) gives "***********".
func CPFLikeDigits(s string) string {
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

// PaddedCPFRuns masks a maximal run of exactly 14 digits starting with "000"
// (a CPF padded to CNPJ length) as 14 asterisks. Other lengths, separators and
// right padding are left alone. A bare CNPJ starting with "000" is masked too.
func PaddedCPFRuns(s string) string {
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

const paddedCPFRunLen = 14
