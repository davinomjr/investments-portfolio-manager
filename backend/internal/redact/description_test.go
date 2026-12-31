package redact

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDescriptionPatterns(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"email", "Pix ana.teste@example.com ok", "Pix [hidden] ok"},
		{"email with plus and subdomain", "ana+x@mail.example.com.br", "[hidden]"},
		{"email already masked", "Pix an***@ex***.com", "Pix [hidden]"},
		{"email starting with 11 digits", "11122233344@example.com", "[hidden]"},
		{"email split by invisible character", "ana\u200B@exam\u00ADple.com", "[hidden]"},
		{"pix key with hyphens", "chave 0f8fad5b-d9cb-469f-a165-70867728950e", "chave [hidden]"},
		{"pix key without hyphens", "chave 0F8FAD5BD9CB469FA16570867728950E", "chave [hidden]"},
		{"pix key with a long digit run", "0f8fad5b-d9cb-469f-a165-123456789012", "[hidden]"},
		{"pix key of digits only", "12345678-1234-1234-1234-123456789012", "[hidden]"},
		{"pix key with small hyphen", "0f8fad5b\uFE63d9cb\uFE63469f\uFE63a165\uFE6370867728950e", "[hidden]"},
		{"pix key split by invisible character", "0f8fad5b-d9cb-469f\u200B-a165-70867728950e", "[hidden]"},
		{"eleven digits", "doc 11122233344", "doc [hidden]"},
		{"ten digits stay", "doc 1112223334", "doc 1112223334"},
		{"formatted person number", "doc 111.222.333-44", "doc [hidden]"},
		{"formatted company number", "cnpj 12.345.678/0001-90", "cnpj [hidden]"},
		{"repeated digits", "doc 00000000000", "doc [hidden]"},
		{"small hyphen joins a run", "doc 111222\uFE6333344", "doc [hidden]"},
		{"run split by invisible character", "doc 111222\u200B33344", "doc [hidden]"},
		{"spaces break a run", "tel 11 98888 7777", "tel 11 98888 7777"},
		{"42 digit run", "id 123456789012345678901234567890123456789012", "id [hidden]"},
		{"70 digit run", strings.Repeat("1234567", 10), "[hidden]"},
		{"dotted run longer than a key", "1234567.12345678901234567890123456789012.1234567 fim", "[hidden] fim"},
		{"digits joined to a key", "1234567890-0f8fad5b-d9cb-469f-a165-70867728950e", "[hidden]"},
		{"run ending in a key's digits", "999.12345678901234567890123456789012ab", "[hidden]ab"},
		{"line breaks and tabs", "a\nb\tc\r\n", "a b c"},
		{"control characters", "a\x00b\x07", "ab"},
		{"typed placeholder", "x [hidden] y", "x [hidden] y"},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Description(tt.in).Text
			if got != tt.want {
				t.Errorf("Description(%q).Text = %q, want %q", tt.in, got, tt.want)
			}
			if again := Description(got).Text; again != got {
				t.Errorf("not idempotent: %q then %q", got, again)
			}
		})
	}
}

func TestDescriptionCutAndSegments(t *testing.T) {
	// Not a hex letter, so a long filler is not read as a key.
	a := func(n int) string { return strings.Repeat("z", n) }
	tests := []struct {
		name     string
		in       string
		text     string
		segments []string
	}{
		{"at the cap", a(300), a(300), []string{a(300)}},
		{"over the cap", a(301), a(300) + "…", []string{a(300)}},
		{"cap counts characters not bytes", strings.Repeat("é", 300), strings.Repeat("é", 300), []string{strings.Repeat("é", 300)}},
		{"cut inside a placeholder", a(295) + " 11122233344 fim", a(295) + " …", []string{a(295) + " "}},
		{"cut one short of a placeholder end", a(293) + "11122233344", a(293) + "…", []string{a(293)}},
		{"placeholder ending at the cap", a(292) + "11122233344 fim", a(292) + "[hidden]…", []string{a(292)}},
		{"placeholder starting at the cap", a(300) + "11122233344", a(300) + "…", []string{a(300)}},
		{"cut inside a typed placeholder", a(297) + "[hidden]", a(297) + "…", []string{a(297)}},
		{"email across the cap", a(290) + " ana.teste@example.com", a(290) + " [hidden]", []string{a(290) + " "}},
		{"segments around placeholders", "de 11122233344 para ana@example.com.", "de [hidden] para [hidden].", []string{"de ", " para ", "."}},
		{"typed placeholder splits too", "x[hidden]y", "x[hidden]y", []string{"x", "y"}},
		{"only a placeholder", "11122233344", "[hidden]", []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want := Cleaned{Text: tt.text, Segments: tt.segments}
			got := Description(tt.in)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("Description(%q) = %#v, want %#v", tt.in, got, want)
			}
			if again := Description(got.Text); !reflect.DeepEqual(again, got) {
				t.Errorf("not idempotent: %#v then %#v", got, again)
			}
		})
	}
}

func FuzzDescription(f *testing.F) {
	for _, seed := range []string{"doc 111.222.333-44", "[hid[hidden]den]", strings.Repeat("z", 295) + " 11122233344", "1234567.12345678901234567890123456789012"} {
		f.Add(seed)
	}
	f.Add(strings.Repeat("z", 285) + " (11) 90000-00001")
	f.Add("pedido 5512345678 03/12 (11) 1234567890")
	f.Fuzz(func(t *testing.T, s string) {
		out := Description(s)
		if n := utf8.RuneCountInString(out.Text); n > 301 {
			t.Errorf("%d characters in %q", n, out.Text)
		}
		if longDigitRun(out.Text, 11) {
			t.Errorf("long digit run in %q", out.Text)
		}
		if again := Description(out.Text); !reflect.DeepEqual(again, out) {
			t.Errorf("not idempotent: %#v then %#v", out, again)
		}
	})
}

func FuzzDescriptionHides(f *testing.F) {
	f.Add("Pix", "fim", uint8(0))
	f.Add("a@", "@b.co", uint8(1))
	f.Add(strings.Repeat("z", 290), "9", uint8(2))
	secrets := []string{"ana.teste@example.com", "0f8fad5b-d9cb-469f-a165-70867728950e", "12.345.678/0001-90"}
	f.Fuzz(func(t *testing.T, before, after string, which uint8) {
		secret := secrets[int(which)%len(secrets)]
		if out := Description(before + " " + secret + " " + after); strings.Contains(out.Text, secret) {
			t.Errorf("%q visible in %q", secret, out.Text)
		}
	})
}

func TestMatches(t *testing.T) {
	const hidden = "de ana.teste@example.com doc 11122233344 chave 0f8fad5b-d9cb-469f-a165-70867728950e"
	tests := []struct {
		name string
		in   string
		term string
		want bool
	}{
		{"part of placeholder", hidden, "den", false},
		{"inside of placeholder", hidden, "hidden", false},
		{"opening bracket", hidden, "[", false},
		{"closing bracket", hidden, "]", false},
		{"whole placeholder", hidden, "[hidden]", false},
		{"real name with the same letters", "Denise 11122233344", "den", true},
		{"typed placeholder", "x [hidden] y", "hidden", false},
		{"hidden email", hidden, "ana.teste@example.com", false},
		{"hidden email domain", hidden, "example", false},
		{"hidden number", hidden, "11122233344", false},
		{"part of hidden number", hidden, "222", false},
		{"hidden key", hidden, "0f8fad5b-d9cb-469f-a165-70867728950e", false},
		{"part of hidden key", hidden, "d9cb", false},
		{"real text between hidden ones", hidden, "chave", true},
		{"across a segment boundary", "ab11122233344cd", "abcd", false},
		{"across a boundary with its spaces", "de 11122233344 para", "de  para", false},
		{"ignores case", "Padaria", "PADA", true},
		{"accent in the text only", "Aplicação", "aplicacao", true},
		{"accent in the term only", "Aplicacao", "Aplicação", true},
		{"text past the cap", strings.Repeat("z", 300) + " padaria", "padaria", false},
		{"cut mark", strings.Repeat("z", 301), "…", false},
		{"remains of a cut placeholder", strings.Repeat("z", 296) + "11122233344", "[hid", false},
		{"empty term", "Padaria", "", false},
		{"only a combining mark", "Padaria", "\u0301", false},
		{"empty term with nothing real", "11122233344", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Description(tt.in).Matches(tt.term); got != tt.want {
				t.Errorf("Description(%q).Matches(%q) = %v, want %v", tt.in, tt.term, got, tt.want)
			}
		})
	}
}
