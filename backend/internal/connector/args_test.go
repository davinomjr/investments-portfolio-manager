package connector

import (
	"context"
	"encoding/json"
	"log"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const argTool = "argument_tool"

// oneArg declares a single argument named value, so each case reads as one form.
func oneArg(form argForm, choices ...string) []argument {
	return []argument{{name: "value", form: form, choices: choices}}
}

// wantSentence is the refusal text for each form, written out so a swapped or
// edited sentence fails here rather than matching accepts() by construction.
var wantSentence = map[argForm]string{
	formMonth:  "a month as YYYY-MM, from 2000 to 2100",
	formDate:   "a date as YYYY-MM-DD, in the years 2000 to 2100",
	formText:   "text of 1 to 200 characters",
	formAmount: "an amount in reais as a JSON number with up to two decimals, at most 1000000000",
	formNext:   "a next value from an earlier result: letters, digits, - or _, up to 200 characters",
}

func TestMCPArgumentSentences(t *testing.T) {
	for form, want := range wantSentence {
		if got := (argument{form: form}).accepts(); got != want {
			t.Errorf("form %d accepts() = %q, want %q", form, got, want)
		}
	}
	if got := (argument{form: formChoice, choices: []string{"food", "rent"}}).accepts(); got != "one of: food, rent" {
		t.Errorf("choice accepts() = %q, want %q", got, "one of: food, rent")
	}
	two := []argument{{name: "month", form: formMonth}, {name: "category", form: formChoice, choices: []string{"food", "rent"}}}
	wantList := "argument_tool takes: month (a month as YYYY-MM, from 2000 to 2100); category (one of: food, rent)"
	if got := listText(argTool, two); got != wantList {
		t.Errorf("listText = %q, want %q", got, wantList)
	}
}

// Two bad arguments: the first in declaration order is named, whatever the
// order the client sent them in.
func TestMCPArgumentFirstBadArgumentIsNamed(t *testing.T) {
	two := []argument{{name: "month", form: formMonth}, {name: "min_amount", form: formAmount}}
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{"both bad", `{"min_amount":"x","month":"y"}`, `argument "month" must be a month as YYYY-MM, from 2000 to 2100`},
		{"second bad", `{"month":"2026-03","min_amount":"x"}`, `argument "min_amount" must be an amount in reais as a JSON number with up to two decimals, at most 1000000000`},
		{"first bad", `{"month":"2026-3","min_amount":1}`, `argument "month" must be a month as YYYY-MM, from 2000 to 2100`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, msg := parseArgs(argTool, two, json.RawMessage(tt.raw)); msg != tt.want {
				t.Errorf("message = %q, want %q", msg, tt.want)
			}
		})
	}
}

func TestMCPArgumentFormsAcceptAndRefuse(t *testing.T) {
	long := strings.Repeat("a", 201)
	tests := []struct {
		name   string
		decl   []argument
		raw    string
		wantOK bool
		want   any
	}{
		{"month valid", oneArg(formMonth), `{"value":"2026-03"}`, true, "2026-03"},
		{"month wrong type", oneArg(formMonth), `{"value":202603}`, false, nil},
		{"month wrong shape", oneArg(formMonth), `{"value":"2026/03"}`, false, nil},
		{"month out of range", oneArg(formMonth), `{"value":"2026-13"}`, false, nil},
		{"month before 2000", oneArg(formMonth), `{"value":"1999-12"}`, false, nil},
		{"month first year", oneArg(formMonth), `{"value":"2000-01"}`, true, "2000-01"},
		{"month last year", oneArg(formMonth), `{"value":"2100-12"}`, true, "2100-12"},
		{"month after 2100", oneArg(formMonth), `{"value":"2101-01"}`, false, nil},
		{"month marker value", oneArg(formMonth), `{"value":"MARKER_TEXT"}`, false, nil},

		{"date valid", oneArg(formDate), `{"value":"2026-02-28"}`, true, "2026-02-28"},
		{"date wrong type", oneArg(formDate), `{"value":20260228}`, false, nil},
		{"date wrong shape", oneArg(formDate), `{"value":"2026-2-28"}`, false, nil},
		{"date out of range", oneArg(formDate), `{"value":"2026-02-30"}`, false, nil},
		{"date year zero", oneArg(formDate), `{"value":"0000-01-01"}`, false, nil},
		{"date marker value", oneArg(formDate), `{"value":"MARKER_TEXT"}`, false, nil},

		{"choice valid", oneArg(formChoice, "food", "rent"), `{"value":"rent"}`, true, "rent"},
		{"choice wrong type", oneArg(formChoice, "food", "rent"), `{"value":1}`, false, nil},
		{"choice not in list", oneArg(formChoice, "food", "rent"), `{"value":"Food"}`, false, nil},
		{"choice marker value", oneArg(formChoice, "food", "rent"), `{"value":"MARKER_TEXT"}`, false, nil},

		{"text valid", oneArg(formText), `{"value":"ana"}`, true, "ana"},
		{"text wrong type", oneArg(formText), `{"value":5}`, false, nil},
		{"text empty", oneArg(formText), `{"value":""}`, false, nil},
		{"text out of range", oneArg(formText), `{"value":"` + long + `"}`, false, nil},
		{"text marker is plain text", oneArg(formText), `{"value":"MARKER_TEXT"}`, true, "MARKER_TEXT"},

		{"amount valid", oneArg(formAmount), `{"value":150.9}`, true, int64(15090)},
		{"amount negative", oneArg(formAmount), `{"value":-5}`, true, int64(-500)},
		{"amount cents only", oneArg(formAmount), `{"value":0.05}`, true, int64(5)},
		{"amount largest", oneArg(formAmount), `{"value":1000000000}`, true, int64(100000000000)},
		{"amount wrong type", oneArg(formAmount), `{"value":"150.90"}`, false, nil},
		{"amount bool", oneArg(formAmount), `{"value":true}`, false, nil},
		{"amount three decimals", oneArg(formAmount), `{"value":150.901}`, false, nil},
		{"amount exponent", oneArg(formAmount), `{"value":1e3}`, false, nil},
		{"amount largest with centavos", oneArg(formAmount), `{"value":1000000000.00}`, true, int64(100000000000)},
		{"amount just over the cap", oneArg(formAmount), `{"value":1000000000.01}`, false, nil},
		{"amount whole part over the cap", oneArg(formAmount), `{"value":1000000001}`, false, nil},
		{"amount marker value", oneArg(formAmount), `{"value":"MARKER_TEXT"}`, false, nil},

		{"next valid", oneArg(formNext), `{"value":"abc-DEF_123"}`, true, "abc-DEF_123"},
		{"next wrong type", oneArg(formNext), `{"value":12}`, false, nil},
		{"next wrong shape", oneArg(formNext), `{"value":"ab c"}`, false, nil},
		{"next out of range", oneArg(formNext), `{"value":"` + long + `"}`, false, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			values, msg := parseArgs(argTool, tt.decl, json.RawMessage(tt.raw))
			if tt.wantOK {
				if msg != "" {
					t.Fatalf("refused with %q, want accepted", msg)
				}
				if got := values["value"]; got != tt.want {
					t.Errorf("value = %v (%T), want %v (%T)", got, got, tt.want, tt.want)
				}
				return
			}
			if msg == "" {
				t.Fatalf("accepted with %v, want refused", values)
			}
			sentence := wantSentence[tt.decl[0].form]
			if tt.decl[0].form == formChoice {
				sentence = "one of: food, rent"
			}
			wantMsg := `argument "value" must be ` + sentence
			if msg != wantMsg {
				t.Errorf("message = %q, want %q", msg, wantMsg)
			}
			if strings.Contains(msg, "MARKER_TEXT") {
				t.Errorf("message carries the marker: %q", msg)
			}
		})
	}
}

func TestMCPArgumentRefusalNeverEchoesInput(t *testing.T) {
	month := oneArg(formMonth)
	tests := []struct {
		name string
		decl []argument
		raw  string
		want string
	}{
		{"marker as name", month, `{"MARKER_TEXT":"2026-03"}`, listText(argTool, month)},
		{"marker as name with bad value", month, `{"MARKER_TEXT":"x"}`, listText(argTool, month)},
		{"marker as name, no arguments", nil, `{"MARKER_TEXT":1}`, argTool + " takes no arguments"},
		{"not an object", month, `"MARKER_TEXT"`, listText(argTool, month)},
		{"array", month, `["MARKER_TEXT"]`, listText(argTool, month)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, msg := parseArgs(argTool, tt.decl, json.RawMessage(tt.raw))
			if msg != tt.want {
				t.Errorf("message = %q, want %q", msg, tt.want)
			}
			if strings.Contains(msg, "MARKER_TEXT") {
				t.Errorf("message carries the marker: %q", msg)
			}
		})
	}
}

// FuzzMCPArgumentRefusalNeverEchoesInput checks that no refusal, for any value or
// name, repeats what the client sent.
func FuzzMCPArgumentRefusalNeverEchoesInput(f *testing.F) {
	for _, s := range []string{"", "2026-03", "1e3", "\"", "\\", "\x00", "ñ"} {
		f.Add(s)
	}
	forms := []argument{
		{name: "value", form: formMonth},
		{name: "value", form: formDate},
		{name: "value", form: formAmount},
		{name: "value", form: formChoice, choices: []string{"food"}},
		{name: "value", form: formText},
		{name: "value", form: formNext},
	}
	f.Fuzz(func(t *testing.T, s string) {
		sent, err := json.Marshal(marker + s)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range forms {
			for _, raw := range []string{
				`{"value":` + string(sent) + `}`,
				`{` + string(sent) + `:1}`,
			} {
				if _, msg := parseArgs(argTool, []argument{decl}, json.RawMessage(raw)); strings.Contains(msg, marker) {
					t.Errorf("refusal %q carries the marker for input %s", msg, raw)
				}
			}
		}
	})
}

func TestMCPArgumentDefaults(t *testing.T) {
	decl := []argument{{name: "month", form: formMonth, def: json.RawMessage(`"2026-03"`)}}
	tests := []struct {
		name    string
		raw     string
		want    any
		wantSet bool
	}{
		{"absent uses default", `{}`, "2026-03", true},
		{"no arguments uses default", ``, "2026-03", true},
		{"null uses default", `{"month":null}`, "2026-03", true},
		{"given value wins", `{"month":"2025-12"}`, "2025-12", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			values, msg := parseArgs(argTool, decl, json.RawMessage(tt.raw))
			if msg != "" {
				t.Fatalf("refused with %q", msg)
			}
			if got, ok := values["month"]; ok != tt.wantSet || got != tt.want {
				t.Errorf("month = %v (set %v), want %v (set %v)", got, ok, tt.want, tt.wantSet)
			}
		})
	}
	values, msg := parseArgs(argTool, oneArg(formMonth), json.RawMessage(`{"value":null}`))
	if msg != "" {
		t.Fatalf("null without a default refused with %q", msg)
	}
	if _, ok := values["value"]; ok {
		t.Errorf("null without a default set a value: %v", values)
	}
}

func TestMCPArgumentsSchemaFromDeclaration(t *testing.T) {
	decl := []argument{
		{name: "month", form: formMonth, def: json.RawMessage(`"2026-03"`)},
		{name: "category", form: formChoice, choices: []string{"food", "rent"}},
		{name: "min_amount", form: formAmount},
	}
	schema := argsSchema(decl)
	if schema["type"] != "object" || schema["additionalProperties"] != false {
		t.Errorf("schema = %v, want a closed object", schema)
	}
	props, ok := schema["properties"].(map[string]any)
	if !ok || len(props) != len(decl) {
		t.Fatalf("properties = %v, want %d entries", schema["properties"], len(decl))
	}
	for _, a := range decl {
		p, ok := props[a.name].(map[string]any)
		if !ok {
			t.Fatalf("no property %q", a.name)
		}
		if desc, _ := p["description"].(string); desc != a.accepts() || desc == "" {
			t.Errorf("%s description = %q, want %q", a.name, desc, a.accepts())
		}
	}
	if got := props["min_amount"].(map[string]any)["type"]; got != "number" {
		t.Errorf("amount type = %v, want number", got)
	}
	if got := props["category"].(map[string]any)["enum"]; len(got.([]string)) != 2 {
		t.Errorf("choice enum = %v, want the two choices", got)
	}
	if got := props["month"].(map[string]any)["default"]; string(got.(json.RawMessage)) != `"2026-03"` {
		t.Errorf("default = %v, want \"2026-03\"", got)
	}
}

// Refusals happen before the handler runs, and neither the answer nor the log
// carries the client's text.
func TestMCPArgumentsRefusedBeforeHandler(t *testing.T) {
	ran := false
	tools := []tool{{
		name: argTool,
		desc: "Takes one month.",
		args: oneArg(formMonth),
		handler: func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			ran = true
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "ok"}}}, nil
		},
	}}
	logs := &lockedBuffer{}
	cs := connectTo(t, newHandler(log.New(logs, "", 0), tools))

	tests := []struct {
		name    string
		args    any
		wantRun bool
		outcome callOutcome
	}{
		{"marker value", map[string]string{"value": marker}, false, outcomeBadArguments},
		{"marker name", map[string]string{marker: "2026-03"}, false, outcomeBadArguments},
		{"valid value", map[string]string{"value": "2026-03"}, true, outcomeOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ran = false
			logs.Reset()
			res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: argTool, Arguments: tt.args})
			if err != nil {
				t.Fatalf("call returned a protocol error: %v", err)
			}
			if ran != tt.wantRun {
				t.Errorf("handler ran = %v, want %v", ran, tt.wantRun)
			}
			text := resultText(t, res)
			if strings.Contains(text, marker) || strings.Contains(logs.String(), marker) {
				t.Errorf("answer %q or log %q carries the marker", text, logs.String())
			}
			m := logLine.FindStringSubmatch(strings.TrimSuffix(logs.String(), "\n"))
			if m == nil || callOutcome(m[2]) != tt.outcome {
				t.Errorf("log = %q, want outcome %q", logs.String(), tt.outcome)
			}
		})
	}
}
