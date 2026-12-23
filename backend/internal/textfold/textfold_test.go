package textfold

import "testing"

func TestFold(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "lowercases", in: "PIX Enviado", want: "pix enviado"},
		{name: "strips diacritics", in: "Aplicação Ção", want: "aplicacao cao"},
		{name: "keeps spaces", in: "  Ãé  ", want: "  ae  "},
		{name: "empty", in: "", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Fold(tt.in); got != tt.want {
				t.Fatalf("Fold(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}
