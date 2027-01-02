package redact

import (
	"reflect"
	"strings"
	"testing"
	"unicode"
)

func TestNameCases(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"plain name", "Mercado Silva", "Mercado Silva"},
		{"line break becomes space", "Loja\nCentro", "Loja Centro"},
		{"tab and crlf become space and trim", "Loja\tSul\r\n", "Loja Sul"},
		{"control characters removed", "Ma\x00ria\x07", "Maria"},
		{"zero-width space removed", "Ma\u200Bria", "Maria"},
		{"digits split by zero-width space", "Ma\u200Bria 123\u200B45", "Maria [hidden]"},
		{"email split by zero-width space", "jo\u200Bao@mail.com", "[hidden]"},
		{"variation selectors removed", "A\uFE0F1234\uFE0F5", "A[hidden]"},
		{"hangul fillers removed", "Ana\u3164 1\u31642\u3164345", "Ana [hidden]"},
		{"four digits stay", "Conta 1234", "Conta 1234"},
		{"five digits hidden", "Conta 12345", "Conta [hidden]"},
		{"formatted account with dot and dash", "Conta 12.345-6", "Conta [hidden]"},
		{"formatted account with slashes", "Conta 12/345/6", "Conta [hidden]"},
		{"dash between four and two digits", "Conta 1234-56", "Conta [hidden]"},
		{"short dotted groups stay", "Conta 1.2.3.4", "Conta 1.2.3.4"},
		{"space breaks a run", "Conta 1234 5678", "Conta 1234 5678"},
		{"fullwidth solidus and hyphen", "Conta 12\uFF0F345\uFF0D6", "Conta [hidden]"},
		{"en dash", "Conta 12\u2013345", "Conta [hidden]"},
		{"two separators in a row still join", "Conta 12..345", "Conta [hidden]"},
		{"trailing dot is not a separator", "Conta 12345.", "Conta [hidden]."},
		{"arabic-indic digits hidden", "\u0661\u0662\u0663\u0664\u0665", "[hidden]"},
		{"fullwidth four digits stay", "\uFF11\uFF12\uFF13\uFF14", "\uFF11\uFF12\uFF13\uFF14"},
		{"email", "Pix joao.silva@mail.com", "Pix [hidden]"},
		{"email starting with 11 digits", "12345678901@mail.com", "[hidden]"},
		{"email masked with asterisks", "jo***@gm***.com", "[hidden]"},
		{"email with many masked characters", "j*****@gmail.com", "[hidden]"},
		{"pix uuid with hyphens", "chave 123e4567-e89b-12d3-a456-426614174000", "chave [hidden]"},
		{"pix uuid without hyphens", "chave 123E4567E89B12D3A456426614174000", "chave [hidden]"},
		{"pix key containing a long digit run", "Pix 12345678-1234-1234-1234-123456789012", "Pix [hidden]"},
		{"pix key with look-alike dashes", "Pix 123e4567\u2011e89b\u201312d3\u2014a456\u2212426614174000", "Pix [hidden]"},
		{"masked email without a top-level part", "joao@gm***", "[hidden]"},
		{"masked top-level part", "joao@gmail.c**", "[hidden]"},
		{"masked domain only", "jo***@***", "[hidden]"},
		{"masked domain with dot", "joao@g***.***", "[hidden]"},
		{"accent as combining mark", "joa\u0303o.silva@mail.com", "[hidden]"},
		{"apostrophe in local part", "o'brien@mail.com", "[hidden]"},
		{"at sign with spaces is not an email", "Loja @ Centro", "Loja @ Centro"},
		{"long digit run without a key form", "Pix 99999999999999999999", "Pix [hidden]"},
		{"only spaces", "   ", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Name(tt.in); got != tt.want {
				t.Errorf("Name(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func FuzzName(f *testing.F) {
	for _, seed := range []string{"Conta 12.345-6", "a\u200B1\u200B2", "12345678901@mail.com", "x\n\t"} {
		f.Add(seed)
	}
	f.Add("(11) 90000-0000 55 11 90000-0000")
	f.Add("pedido 55 11 90000-0000 (12) 2030-01-15")
	f.Fuzz(func(t *testing.T, s string) {
		out := Name(s)
		if strings.ContainsAny(out, "\n\r\t") {
			t.Errorf("line break in %q", out)
		}
		for _, r := range out {
			if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
				t.Errorf("control or format rune %U in %q", r, out)
			}
		}
		if longDigitRun(out, nameDigits) {
			t.Errorf("digit run of %d or more in %q", nameDigits, out)
		}
		if again := Name(out); again != out {
			t.Errorf("not idempotent: %q then %q", out, again)
		}
	})
}

// longDigitRun reports whether a run of digits and separators holds limit or more digits.
func longDigitRun(s string, limit int) bool {
	digits := 0
	for _, r := range s {
		switch {
		case unicode.IsDigit(r):
			digits++
			if digits >= limit {
				return true
			}
		case isRunSeparator(r):
		default:
			digits = 0
		}
	}
	return false
}

func TestLabels(t *testing.T) {
	tests := []struct {
		name  string
		items []Named
		want  map[string]string
	}{
		{
			name:  "distinct names keep their text",
			items: []Named{{"2", "Mercado"}, {"1", "Loja"}},
			want:  map[string]string{"1": "Loja", "2": "Mercado"},
		},
		{
			name:  "equal after cleaning are numbered in id order",
			items: []Named{{"b", "Loja\u200B"}, {"a", "Loja"}},
			want:  map[string]string{"a": "Loja (1)", "b": "Loja (2)"},
		},
		{
			name:  "trailing line break makes names equal",
			items: []Named{{"b", "Maria\n"}, {"a", "Maria"}},
			want:  map[string]string{"a": "Maria (1)", "b": "Maria (2)"},
		},
		{
			name:  "number skips a stored name already taken",
			items: []Named{{"a", "Loja (1)"}, {"b", "Loja"}, {"c", "Loja"}},
			want:  map[string]string{"a": "Loja (1)", "b": "Loja (2)", "c": "Loja (3)"},
		},
		{
			name:  "cleaned name that ends like a number",
			items: []Named{{"a", "Loja 2"}, {"b", "Loja 2"}},
			want:  map[string]string{"a": "Loja 2 (1)", "b": "Loja 2 (2)"},
		},
		{
			name:  "hidden digits are equal and numbered",
			items: []Named{{"a", "Conta 12345"}, {"b", "Conta 67890"}},
			want:  map[string]string{"a": "Conta [hidden] (1)", "b": "Conta [hidden] (2)"},
		},
		{
			name:  "empty names are numbered without a leading space",
			items: []Named{{"a", "\u200B"}, {"b", ""}},
			want:  map[string]string{"a": "(1)", "b": "(2)"},
		},
		{
			name:  "empty input",
			items: nil,
			want:  map[string]string{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Labels(tt.items); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Labels() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLabelsOrderIndependent(t *testing.T) {
	items := []Named{{"c", "Loja"}, {"a", "Loja\u200B"}, {"b", "Loja"}, {"d", "Mercado"}}
	want := map[string]string{"a": "Loja (1)", "b": "Loja (2)", "c": "Loja (3)", "d": "Mercado"}
	perms := [][]int{
		{0, 1, 2, 3}, {0, 1, 3, 2}, {0, 2, 1, 3}, {0, 2, 3, 1}, {0, 3, 1, 2}, {0, 3, 2, 1},
		{1, 0, 2, 3}, {1, 0, 3, 2}, {1, 2, 0, 3}, {1, 2, 3, 0}, {1, 3, 0, 2}, {1, 3, 2, 0},
		{2, 0, 1, 3}, {2, 0, 3, 1}, {2, 1, 0, 3}, {2, 1, 3, 0}, {2, 3, 0, 1}, {2, 3, 1, 0},
		{3, 0, 1, 2}, {3, 0, 2, 1}, {3, 1, 0, 2}, {3, 1, 2, 0}, {3, 2, 0, 1}, {3, 2, 1, 0},
	}
	for _, p := range perms {
		in := make([]Named, len(items))
		for i, j := range p {
			in[i] = items[j]
		}
		if got := Labels(in); !reflect.DeepEqual(got, want) {
			t.Errorf("order %v: Labels() = %v, want %v", p, got, want)
		}
	}
}
