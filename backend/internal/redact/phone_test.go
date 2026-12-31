package redact

import (
	"reflect"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/testfixture"
)

func TestPhoneHiddenAloneAndInASentence(t *testing.T) {
	for _, h := range testfixture.PhoneHidden {
		t.Run(h.Note, func(t *testing.T) {
			if got := Description(h.Text).Text; got != "[hidden]" {
				t.Errorf("Description(%q) = %q, want [hidden]", h.Text, got)
			}
			if got := Description("pedido " + h.Text + " fim").Text; got != "pedido [hidden] fim" {
				t.Errorf("in a sentence: %q", got)
			}
			if got := Name(h.Text); got != "[hidden]" {
				t.Errorf("Name(%q) = %q, want [hidden]", h.Text, got)
			}
		})
	}
}

func TestPhoneNearMissesStay(t *testing.T) {
	for _, m := range testfixture.PhoneNearMisses {
		t.Run(m.Note, func(t *testing.T) {
			got := Description(m.Text)
			if got.Text != m.Text {
				t.Errorf("Description(%q) = %q, want it unchanged", m.Text, got.Text)
			}
			if again := Description(got.Text); !reflect.DeepEqual(again, got) {
				t.Errorf("not idempotent: %#v then %#v", got, again)
			}
		})
	}
}

func TestPhoneShortDateNeverSuppliesDigits(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"installment between the digits stays", "(11) 9000 03/12", "(11) 9000 03/12"},
		{"digits after an installment join", "(11) 9000 03/12 0000", "[hidden]"},
		{"date with year between the digits stays", "(11) 9000 03/12/2026", "(11) 9000 03/12/2026"},
		{"country code and an installment stay", "55 11 9000 03/12", "55 11 9000 03/12"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Description(tt.in).Text; got != tt.want {
				t.Errorf("Description(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestPhoneRunThroughSeparatorIsHiddenWhole(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"digits before a country code", "1234567.55.11.90000-0000", "[hidden]"},
		{"digits before, with a sentence after", "1234567.55.11.90000-0000 fim", "[hidden] fim"},
		{"digits after a number through a slash", "55.11.90000-0000/1234567", "[hidden]"},
		{"long run after a bracketed area code", "(11) 90000-0000.12345678901", "(11) [hidden]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Description(tt.in).Text; got != tt.want {
				t.Errorf("Description(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestPhoneNumbersInARowAreEachHidden(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"(11) 90000-0000, (11) 90000-0000", "[hidden], [hidden]"},
		{"(11) 90000-0000 (11) 90000-0000", "[hidden] [hidden]"},
		{"55 11 90000-0000 55 11 90000-0000", "[hidden] [hidden]"},
	}
	for _, tt := range tests {
		if got := Description(tt.in).Text; got != tt.want {
			t.Errorf("Description(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestPhoneSecondPassHidesANumberTheCutLeft(t *testing.T) {
	// The ten-digit number is not a phone number until the cut removes its last digit.
	in := strings.Repeat("z", 285) + " (11) 90000-00001"
	want := strings.Repeat("z", 285) + " [hidden]\u2026"
	if got := Description(in).Text; got != want {
		t.Errorf("Description(%q) = %q, want %q", in, got, want)
	}
}

func TestPhoneCleaningTwiceIsTheSameAcrossTheCut(t *testing.T) {
	texts := []string{"(11) 1234567890", "pedido 5512345678 03/12", "(11) 90000-00001", "(11) 90000-0000"}
	for pad := 0; pad <= 310; pad++ {
		for _, text := range texts {
			in := strings.Repeat("z", pad) + " " + text
			once := Description(in)
			if again := Description(once.Text); !reflect.DeepEqual(again, once) {
				t.Errorf("pad %d, %q: %#v then %#v", pad, text, once, again)
			}
		}
	}
}

func TestPhoneNumberAcrossTheCutIsHidden(t *testing.T) {
	in := strings.Repeat("z", 293) + " (11) 90000-0000"
	if got := Description(in).Text; strings.ContainsAny(got, "0123456789") {
		t.Errorf("digits visible in %q", got)
	}
}

func TestPhoneStepRunsAfterPixKeys(t *testing.T) {
	// The key's last group is twelve digits, which look like a phone number on their own.
	in := "chave 0f8fad5b-d9cb-469f-a165-551190000000"
	if got := Description(in).Text; got != "chave [hidden]" {
		t.Errorf("Description(%q) = %q, want chave [hidden]", in, got)
	}
}

func TestPhoneNameLengthIsCharacters(t *testing.T) {
	for _, h := range testfixture.PhoneHidden {
		if !h.IsNameLength() {
			t.Errorf("%q has %d characters, want a name-length entry", h.Text, len([]rune(h.Text)))
		}
	}
	long := testfixture.HiddenText{Text: strings.Repeat("é", testfixture.NameLengthMax+1)}
	if long.IsNameLength() {
		t.Errorf("%d characters counted as name-length", len([]rune(long.Text)))
	}
}
