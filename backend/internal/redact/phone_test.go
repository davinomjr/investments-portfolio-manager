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
		{"long run after a bracketed area code", "(11) 90000-0000.12345678901", "[hidden]"},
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

func TestPhoneNumberFollowedByAnyText(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"pix (11) 90000-0000 123 fim", "pix [hidden] 123 fim"},
		{"+55 11 90000-0000 123", "[hidden] 123"},
		{"(11) 9000-0000 12", "[hidden] 12"},
		{"(11) 90000-0000 15-03", "[hidden] 15-03"},
		{"(11) 90000-0000 03/12 5", "[hidden] 03/12 5"},
		{"(11) 90000-0000 5 6", "[hidden] 5 6"},
		{"(11) 90000-0000 11 90000-0000", "[hidden] 11 90000-0000"},
		{"(11) 90000-0000-5", "[hidden]"},
		{"(11) 90000-0000.1", "[hidden]"},
		{"(11) 90000-00001", "(11) 90000-00001"},
	}
	for _, tt := range tests {
		if got := Description(tt.in).Text; got != tt.want {
			t.Errorf("Description(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// Every ordered pair of hidden numbers, joined, leaves no digit and no part of a number.
func TestPhoneNumbersJoinedHiddenInEveryPair(t *testing.T) {
	joiners := []string{" ", ", ", "/", "-", "."}
	for _, a := range testfixture.PhoneHidden {
		for _, b := range testfixture.PhoneHidden {
			for _, j := range joiners {
				in := a.Text + j + b.Text
				for name, got := range map[string]string{"Description": Description(in).Text, "Name": Name(in)} {
					if left := strings.Trim(strings.ReplaceAll(got, "[hidden]", ""), " ,/.-"); left != "" || strings.ContainsAny(got, "0123456789") {
						t.Errorf("%s(%q) = %q, leaves %q", name, in, got, left)
					}
				}
			}
		}
	}
}

func TestPhoneNamesHideEachNumberInARow(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"(11) 90000-0000 (11) 90000-0000", "[hidden] [hidden]"},
		{"(11) 90000-0000 123 fim", "[hidden] 123 fim"},
	}
	for _, tt := range tests {
		if got := Name(tt.in); got != tt.want {
			t.Errorf("Name(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// A hidden number must stay hidden whatever text follows it, with a space in between.
func FuzzPhoneNumberNotVisible(f *testing.F) {
	f.Add("pix", "fim", uint8(0))
	f.Add("1234567", "/5", uint8(4))
	f.Add(strings.Repeat("z", 290), "2030-01-15", uint8(9))
	f.Fuzz(func(t *testing.T, before, after string, which uint8) {
		shape := testfixture.PhoneHidden[int(which)%len(testfixture.PhoneHidden)].Text
		if out := Description(before + " " + shape + " " + after).Text; strings.Contains(out, shape) {
			t.Errorf("%q visible in %q", shape, out)
		}
	})
}

func TestPhoneCleaningTwiceGivesTheSameTextWithDigitRuns(t *testing.T) {
	in := "12345678901(12)00009000(12)11(11)9000+"
	once := Description(in).Text
	if want := "[hidden][hidden][hidden]+"; once != want {
		t.Errorf("Description(%q) = %q, want %q", in, once, want)
	}
	if again := Description(once).Text; again != once {
		t.Errorf("not stable: %q then %q", once, again)
	}
}

func TestPhoneOrderNumberBeforeAPhoneNumber(t *testing.T) {
	tests := []struct {
		in, want, name string
	}{
		{"pedido 5512345678 (11) 90000-0000", "pedido [hidden]", "pedido [hidden]"},
		{"pedido 5512345678 55 11 90000-0000", "pedido [hidden]", "pedido [hidden]"},
		{"pedido 5512345678 03/12 (11) 90000-0000", "pedido [hidden]", "pedido [hidden]"},
		{"(11) 1234-567 55 11 90000-0000", "[hidden]", ""},
	}
	for _, tt := range tests {
		if got := Description(tt.in).Text; got != tt.want {
			t.Errorf("Description(%q) = %q, want %q", tt.in, got, tt.want)
		}
		if tt.name != "" {
			if got := Name(tt.in); got != tt.name {
				t.Errorf("Name(%q) = %q, want %q", tt.in, got, tt.name)
			}
		}
	}
}

// A 55 order number in front of any hidden shape: the output ends with the placeholder, so
// no digit of the number follows it.
func TestPhoneOrderNumberInFrontOfEveryShape(t *testing.T) {
	orders := []string{"pedido 5512345678", "5512345678", "pedido 55 12 345678", "pedido 551234567890 "}
	for _, order := range orders {
		for _, h := range testfixture.PhoneHidden {
			for _, sep := range []string{" ", ", "} {
				in := order + sep + h.Text
				if got := Description(in).Text; !strings.HasSuffix(got, "[hidden]") {
					t.Errorf("Description(%q) = %q, want it to end with [hidden]", in, got)
				}
			}
		}
	}
}

func TestPhoneNearMissStaysAfterAnOrderNumber(t *testing.T) {
	for _, in := range []string{"pedido 5512345678", "pedido 5512345678 03/12", "(11) 1234-567", "(11) 1234-567 fim"} {
		if got := Description(in).Text; got != in {
			t.Errorf("Description(%q) = %q, want it unchanged", in, got)
		}
	}
}
