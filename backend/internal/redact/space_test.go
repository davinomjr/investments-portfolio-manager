package redact

import (
	"strings"
	"testing"
	"unicode"
)

// unicodeSpaces lists one character from each Unicode space class the redactor must treat as a space.
var unicodeSpaces = []rune{'\u00A0', '\u2000', '\u2005', '\u200A', '\u202F', '\u205F', '\u3000', '\u1680'}

func TestUnicodeSpacesCleanLikeSpaces(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"no-break space in a name", "Loja\u00A0Azul", "Loja Azul"},
		{"ideographic space in a name", "Loja\u3000Azul", "Loja Azul"},
		{"en quad in a description", "pagamento\u2000de\u2000conta", "pagamento de conta"},
		{"narrow no-break space in a description", "pix\u202Fenviado", "pix enviado"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Name(tt.in); got != tt.want {
				t.Errorf("Name(%q) = %q, want %q", tt.in, got, tt.want)
			}
			if got := Description(tt.in).Text; got != tt.want {
				t.Errorf("Description(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestUnicodeSpaceSearchMatchesNormalSpace(t *testing.T) {
	for _, sp := range unicodeSpaces {
		in := "pagamento" + string(sp) + "de conta"
		c := Description(in)
		if !c.Matches("pagamento de") {
			t.Errorf("text with %U: Matches with a normal space = false", sp)
		}
		if !c.Matches("pagamento" + string(sp) + "de") {
			t.Errorf("text with %U: Matches with the same space = false", sp)
		}
		if !Description("pagamento de conta").Matches("pagamento" + string(sp) + "de") {
			t.Errorf("plain text: Matches with %U = false", sp)
		}
	}
}

func TestHiddenNumberIsNotFoundBySearch(t *testing.T) {
	c := Description("pedido (11)\u00A090000-0000 fim")
	for _, term := range []string{"90000", "0000", "11", "(11)", "9000 0000", "90000\u00A00000"} {
		if c.Matches(term) {
			t.Errorf("Matches(%q) = true for a hidden number", term)
		}
	}
}

func FuzzUnicodeSpacesAreAsciiSpaces(f *testing.F) {
	f.Add("Loja\u00A0Azul 90000-0000")
	f.Add("(11)\u3000900000000 pix\u2003enviado")
	f.Fuzz(func(t *testing.T, s string) {
		ascii := strings.Map(func(r rune) rune {
			if unicode.Is(unicode.Zs, r) {
				return ' '
			}
			return r
		}, s)
		if got, want := Name(s), Name(ascii); got != want {
			t.Errorf("Name(%q) = %q, want %q", s, got, want)
		}
		if got, want := Description(s).Text, Description(ascii).Text; got != want {
			t.Errorf("Description(%q) = %q, want %q", s, got, want)
		}
	})
}
