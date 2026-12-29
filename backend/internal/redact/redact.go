// Package redact hides emails, random Pix keys and long digit runs in text an AI agent may
// read. It depends on nothing else in the app.
package redact

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

const placeholder = "[hidden]"

// nameDigits is the shortest digit run hidden in a name. Four digits stay, so a card's
// last four digits can tell cards apart.
const nameDigits = 5

// A domain with '*' is a masked one, with or without a dot and a top-level part. Combining
// marks belong to the address, so an accent stored as two characters is not split.
var emailPattern = regexp.MustCompile(`[\p{L}\p{M}\p{N}._%+*'-]+@(?:[\p{L}\p{M}\p{N}.-]*\*[\p{L}\p{M}\p{N}.*-]*|[\p{L}\p{M}\p{N}-]+(?:\.[\p{L}\p{M}\p{N}-]+)*\.\p{L}{2,})`)

// dashChars is shared by the key pattern and isRunSeparator, so a key typed with a
// word processor's dash is hidden like any other.
const dashChars = "-\u2010\u2011\u2012\u2013\u2014\u2015\u2212\uFE58\uFF0D"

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
	cleaned := make([]string, len(sorted))
	counts := map[string]int{}
	for i, it := range sorted {
		cleaned[i] = Name(it.Name)
		counts[cleaned[i]]++
	}
	// A unique name keeps its text, so a numbered label must never equal one.
	taken := map[string]bool{}
	for base, n := range counts {
		if n == 1 {
			taken[base] = true
		}
	}
	next := map[string]int{}
	out := make(map[string]string, len(sorted))
	for i, it := range sorted {
		base := cleaned[i]
		label := base
		if counts[base] > 1 {
			n := max(next[base], 1)
			for taken[numbered(base, n)] {
				n++
			}
			label = numbered(base, n)
			taken[label] = true
			next[base] = n + 1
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
		if isInvisible(r) {
			return -1
		}
		return r
	}, s)
	s = emailPattern.ReplaceAllString(s, placeholder)
	s = pixKeyPattern.ReplaceAllString(s, placeholder)
	s = hideDigitRuns(s, minDigits)
	return strings.TrimSpace(s)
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
		'\u2024', '\u2044', '\u2215', '\uFE52', '\uFE63', '\uFF0E', '\uFF0F':
		return true
	}
	return false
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
