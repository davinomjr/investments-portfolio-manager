// Package redact hides emails, random Pix keys, phone numbers and long digit runs in text an
// AI agent may read. It depends on no app data or services.
package redact

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"investments-portfolio-manager/backend/internal/textfold"
)

const placeholder = "[hidden]"

// nameDigits is the shortest digit run hidden in a name. Four digits stay, so a card's
// last four digits can tell cards apart.
const nameDigits = 5

// descriptionDigits lets dates, amounts and order numbers in a description stay readable.
const descriptionDigits = 11

const (
	descriptionMax = 300
	cutMark        = "\u2026"
)

// A domain with '*' is a masked one, with or without a dot and a top-level part. Combining
// marks belong to the address, so an accent stored as two characters is not split.
var emailPattern = regexp.MustCompile(`[\p{L}\p{M}\p{N}._%+*'-]+@(?:[\p{L}\p{M}\p{N}.-]*\*[\p{L}\p{M}\p{N}.*-]*|[\p{L}\p{M}\p{N}-]+(?:\.[\p{L}\p{M}\p{N}-]+)*\.\p{L}{2,})`)

// dashChars is shared by the key pattern and isRunSeparator, so a key typed with a
// word processor's dash is hidden like any other.
const dashChars = "-\u2010\u2011\u2012\u2013\u2014\u2015\u2212\uFE58\uFE63\uFF0D"

var pixKeyPattern = regexp.MustCompile(`(?i)[0-9a-f]{8}[` + dashChars + `]?[0-9a-f]{4}[` + dashChars + `]?[0-9a-f]{4}[` + dashChars + `]?[0-9a-f]{4}[` + dashChars + `]?[0-9a-f]{12}`)

// Named is an id with the name it is stored under.
type Named struct {
	ID   string
	Name string
}

// Name cleans a name for display and hides every run of five or more digits.
func Name(s string) string {
	return clean(s, nameDigits)
}

// Cleaned is a description ready to show. Segments is the text that was really there,
// without placeholders or the cut mark, so a search has nothing hidden to hit.
type Cleaned struct {
	Text     string
	Segments []string
}

// Description cleans a description, hides phone numbers and runs of eleven or more digits, and
// caps its length.
// A placeholder already typed in the input is treated like one added here.
func Description(s string) Cleaned {
	// The cut can leave exactly 8 or 9 digits where the whole text had more.
	text := hidePhones(cut(clean(s, descriptionDigits)))
	// A trailing mark is dropped even if typed, so cleaning twice gives the same segments.
	segments := strings.Split(strings.TrimSuffix(text, cutMark), placeholder)
	segments = slices.DeleteFunc(segments, func(seg string) bool { return seg == "" })
	return Cleaned{Text: text, Segments: segments}
}

// Matches reports whether one segment holds term, ignoring case and accents. A term that
// folds to nothing matches nothing.
func (c Cleaned) Matches(term string) bool {
	return c.Matcher()(term)
}

// Matcher is Matches with the segments folded once, for checking many terms.
func (c Cleaned) Matcher() func(term string) bool {
	folded := make([]string, len(c.Segments))
	for i, seg := range c.Segments {
		folded[i] = textfold.Fold(asciiSpaces(seg))
	}
	return func(term string) bool {
		want := textfold.Fold(asciiSpaces(term))
		return want != "" && slices.ContainsFunc(folded, func(seg string) bool {
			return strings.Contains(seg, want)
		})
	}
}

// asciiSpaces turns every Unicode space into an ASCII space, so a search typed with either
// kind of space finds the same text.
func asciiSpaces(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Zs, r) {
			return ' '
		}
		return r
	}, s)
}

// cut keeps at most descriptionMax characters and marks what it shortened. A placeholder
// is kept whole or dropped, or its remains would be searchable as real text.
func cut(s string) string {
	rs := []rune(s)
	if len(rs) <= descriptionMax {
		return s
	}
	end := len(string(rs[:descriptionMax]))
	for from := 0; ; {
		i := strings.Index(s[from:], placeholder)
		if i < 0 || from+i >= end {
			break
		}
		from += i + len(placeholder)
		if from > end {
			end = from - len(placeholder)
		}
	}
	return s[:end] + cutMark
}

// Labels returns a display name for each id, cleaned with Name. Ids that share a cleaned
// name are numbered in id order, and a number is skipped if the label is already taken.
func Labels(items []Named) map[string]string {
	sorted := append([]Named(nil), items...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].ID != sorted[j].ID {
			return sorted[i].ID < sorted[j].ID
		}
		return sorted[i].Name < sorted[j].Name
	})
	cleaned := make([]Named, len(sorted))
	for i, it := range sorted {
		cleaned[i] = Named{ID: it.ID, Name: Name(it.Name)}
	}
	return Number(cleaned, nil)
}

// Number labels names that are already clean, in the order given. Equal names are numbered
// from 1. A name in fixed keeps its text and takes no number, but still counts as a share.
func Number(items []Named, fixed []string) map[string]string {
	counts := map[string]int{}
	for _, it := range items {
		counts[it.Name]++
	}
	for _, text := range fixed {
		counts[text]++
	}
	// A unique name keeps its text, so a numbered label must never equal one.
	taken := map[string]bool{}
	for base, n := range counts {
		if n == 1 {
			taken[base] = true
		}
	}
	next := map[string]int{}
	out := make(map[string]string, len(items))
	for _, it := range items {
		label := it.Name
		if counts[it.Name] > 1 {
			n := max(next[it.Name], 1)
			for taken[numbered(it.Name, n)] {
				n++
			}
			label = numbered(it.Name, n)
			taken[label] = true
			next[it.Name] = n + 1
		}
		out[it.ID] = label
	}
	return out
}

// numbered trims so an empty name gets "(1)" rather than a leading space.
func numbered(base string, n int) string {
	return strings.TrimSpace(fmt.Sprintf("%s (%d)", base, n))
}

// clean runs the shared steps in order. Emails and keys go before digits, or a digit
// rule would leave half of them behind.
func clean(s string, minDigits int) string {
	s = strings.Map(func(r rune) rune {
		switch r {
		case '\n', '\r', '\t', '\v', '\f', '\u0085', '\u2028', '\u2029':
			return ' '
		}
		if unicode.Is(unicode.Zs, r) {
			return ' '
		}
		if isInvisible(r) {
			return -1
		}
		return r
	}, s)
	s = emailPattern.ReplaceAllString(s, placeholder)
	s = hideKeys(s)
	s = hidePhones(s)
	s = hideDigitRuns(s, minDigits)
	// Hiding a run can leave a number that touches no digit any more.
	s = hidePhones(s)
	return strings.TrimSpace(s)
}

// hideKeys replaces each key together with any digit run it only partly covers, or the
// rest of a long run would be too short for the digit rule and stay visible.
func hideKeys(s string) string {
	var b strings.Builder
	done := 0
	for _, m := range pixKeyPattern.FindAllStringIndex(s, -1) {
		start, end := m[0], m[1]
		if first, _ := utf8.DecodeRuneInString(s[start:]); unicode.IsDigit(first) {
			start = runStart(s, done, start)
		}
		if last, _ := utf8.DecodeLastRuneInString(s[:end]); unicode.IsDigit(last) {
			end = runEnd(s, max(end, done))
		}
		if start >= done {
			b.WriteString(s[done:start])
			b.WriteString(placeholder)
		}
		done = max(done, end)
	}
	b.WriteString(s[done:])
	return b.String()
}

// runStart returns where the digit run that continues at start begins, looking no further
// back than floor. Text already replaced is not scanned again, so long input stays linear.
func runStart(s string, floor, start int) int {
	for i := start; i > floor; {
		r, n := utf8.DecodeLastRuneInString(s[:i])
		i -= n
		if unicode.IsDigit(r) {
			start = i
		} else if !isRunSeparator(r) {
			break
		}
	}
	return start
}

// runEnd returns where the digit run that continues at end finishes.
func runEnd(s string, end int) int {
	for i := end; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		i += n
		if unicode.IsDigit(r) {
			end = i
		} else if !isRunSeparator(r) {
			break
		}
	}
	return end
}

// isInvisible covers controls and format characters, plus the variation selectors and
// Hangul fillers, which Unicode does not class as format characters. Removing them joins
// the text around them, so "1\u200b2" becomes "12".
func isInvisible(r rune) bool {
	if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
		return true
	}
	if (r >= 0xFE00 && r <= 0xFE0F) || (r >= 0xE0100 && r <= 0xE01EF) || (r >= 0x180B && r <= 0x180F) {
		return true
	}
	switch r {
	case 0x034F, 0x115F, 0x1160, 0x17B4, 0x17B5, 0x3164, 0xFFA0:
		return true
	}
	return false
}

// isRunSeparator lists the dash, dot and slash look-alikes that keep a digit run going.
// Spaces are not in the list, so "1234 5678" stays as two short runs.
func isRunSeparator(r rune) bool {
	if strings.ContainsRune(dashChars, r) {
		return true
	}
	switch r {
	case '.', '/',
		'\u2024', '\u2044', '\u2215', '\uFE52', '\uFF0E', '\uFF0F':
		return true
	}
	return false
}

// phoneGap may stand between the digits of a phone number, and in front of its groups.
const phoneGap = `[` + dashChars + ` .()]*`

// phonePattern: group 1 is the prefix, group 2 the 9 or 8 digits. The digit after them
// must not touch them; a separator before another digit is left to the run rule. The
// leading character is consumed; it must not be a digit.
var phonePattern = regexp.MustCompile(`(?:^|[^0-9])` +
	`((?:\+?` + phoneGap + `55` + phoneGap + `[0-9]{2}|\(` + phoneGap + `[0-9]{2}` + phoneGap + `\)))` +
	`((?:` + phoneGap + `[0-9]){9}|(?:` + phoneGap + `[0-9]){8})` +
	`(?:[^0-9]|$)`)

// phoneDate is a date after a bracketed area code, which stays: three groups, a year
// from 1900 to 2099 first or last.
var phoneDate = regexp.MustCompile(`^\(` + phoneGap + `[0-9]{2}` + phoneGap + `\)` + phoneGap +
	`(?:([0-9]{4})[` + dashChars + ` .]([0-9]{1,2})[` + dashChars + ` .]([0-9]{1,2})|` +
	`([0-9]{1,2})[` + dashChars + ` .]([0-9]{1,2})[` + dashChars + ` .]([0-9]{4}))$`)

// shortDate is a day and month, or an installment, with an optional year.
var shortDate = regexp.MustCompile(`\p{Nd}{2}/\p{Nd}{2}(?:/\p{Nd}{4})?`)

// hidePhones replaces each Brazilian phone number with a placeholder. A short date that
// stands alone is set aside first, so its digits never complete a number; digits on either
// side of it join, so the span is hidden whole.
func hidePhones(s string) string {
	n, at := phoneDigits(s)
	var b strings.Builder
	done, pos := 0, 0
	for pos < len(n) {
		from := max(pos-1, 0)
		m := phonePattern.FindStringSubmatchIndex(n[from:])
		if m == nil {
			break
		}
		start, end := from+m[2], from+m[5]
		// The gap in front of a 55 is text before the number, not part of it.
		for start < end {
			r, w := utf8.DecodeRuneInString(n[start:])
			if !strings.ContainsRune(" ."+dashChars, r) {
				break
			}
			start += w
		}
		if n[start] == '(' && isPhoneDate(n[start:end]) {
			pos = end
			continue
		}
		oStart, oEnd := runStart(s, done, at[start]), at[end]
		if last, _ := utf8.DecodeLastRuneInString(s[:oEnd]); unicode.IsDigit(last) {
			oEnd = runEnd(s, max(oEnd, done))
		}
		if oStart >= done {
			b.WriteString(s[done:oStart])
			b.WriteString(placeholder)
		}
		done = max(done, oEnd)
		// The search resumes after the prefix, so a number that starts inside the digits is found.
		pos = from + m[4]
	}
	b.WriteString(s[done:])
	return b.String()
}

// isPhoneDate reports whether a bracketed area code is followed by a valid calendar date.
func isPhoneDate(c string) bool {
	m := phoneDate.FindStringSubmatch(c)
	if m == nil {
		return false
	}
	y, mo, d := m[1], m[2], m[3]
	if y == "" {
		y, mo, d = m[6], m[5], m[4]
	}
	year, _ := strconv.Atoi(y)
	month, _ := strconv.Atoi(mo)
	day, _ := strconv.Atoi(d)
	if year < 1900 || year > 2099 {
		return false
	}
	t := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	return t.Year() == year && int(t.Month()) == month && t.Day() == day
}

// phoneDigits returns s with every digit as an ASCII digit and without the set-aside dates,
// and the byte offset in s of each byte of the result, plus the end of s.
func phoneDigits(s string) (string, []int) {
	var b strings.Builder
	at := make([]int, 0, len(s)+1)
	var dates [][2]int
	for _, m := range shortDate.FindAllStringIndex(s, -1) {
		if !joinsDigit(s, m[0], m[1]) {
			dates = append(dates, [2]int{m[0], m[1]})
		}
	}
	for i, k := 0, 0; i < len(s); {
		if k < len(dates) && i == dates[k][0] {
			i = dates[k][1]
			k++
			continue
		}
		r, w := utf8.DecodeRuneInString(s[i:])
		if unicode.IsDigit(r) {
			b.WriteByte(byte('0' + digitValue(r)))
			at = append(at, i)
		} else {
			b.WriteString(s[i : i+w])
			for range w {
				at = append(at, i)
			}
		}
		i += w
	}
	return b.String(), append(at, len(s))
}

// joinsDigit reports whether a digit stands next to s[from:to] through separators only, on
// either side. Such a digit run continues through the match, so the match is not on its own.
func joinsDigit(s string, from, to int) bool {
	i := from
	for i > 0 {
		r, w := utf8.DecodeLastRuneInString(s[:i])
		if !isRunSeparator(r) {
			break
		}
		i -= w
	}
	if before, _ := utf8.DecodeLastRuneInString(s[:i]); unicode.IsDigit(before) {
		return true
	}
	j := to
	for j < len(s) {
		r, w := utf8.DecodeRuneInString(s[j:])
		if !isRunSeparator(r) {
			break
		}
		j += w
	}
	after, _ := utf8.DecodeRuneInString(s[j:])
	return unicode.IsDigit(after)
}

// digitValue returns the value of a decimal digit. Each block of ten digits in Unicode
// starts at zero, so the offset from the block's first digit is the value.
func digitValue(r rune) int {
	z := r
	for unicode.IsDigit(z - 1) {
		z--
	}
	return int(r-z) % 10
}

// hideDigitRuns replaces each run with at least minDigits digits. A run is digits joined
// by single separators; the digit count ignores the separators.
func hideDigitRuns(s string, minDigits int) string {
	rs := []rune(s)
	var b strings.Builder
	for i := 0; i < len(rs); {
		if !unicode.IsDigit(rs[i]) {
			b.WriteRune(rs[i])
			i++
			continue
		}
		end, digits := i, 0
		for end < len(rs) {
			if unicode.IsDigit(rs[end]) {
				digits++
				end++
				continue
			}
			// Several separators in a row still join the digits on either side.
			j := end
			for j < len(rs) && isRunSeparator(rs[j]) {
				j++
			}
			if j == end || j >= len(rs) || !unicode.IsDigit(rs[j]) {
				break
			}
			end = j
		}
		if digits >= minDigits {
			b.WriteString(placeholder)
		} else {
			b.WriteString(string(rs[i:end]))
		}
		i = end
	}
	return b.String()
}
