package connector

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	configurationDoc = "../../../docs/configuration.md"
	monthlyReviewDoc = "../../../docs/monthly-review.md"
)

// describedDefaults are defaults that no schema holds: the tool works them out at each call.
var describedDefaults = map[string]map[string]string{
	"get_portfolio_history": {
		"from": "the first day of the month 11 months before the month of `to`",
		"to":   "today in Brazil time",
	},
}

// describedRules are sentences a tool's section must say beyond its arguments.
var describedRules = map[string][]string{
	"list_transactions": {"every stored month is covered"},
}

var (
	headingLine = regexp.MustCompile("(?m)^(#{1,6}) (.*)$")
	toolHeading = regexp.MustCompile("^#### `([a-z_]+)`$")
	argRow      = regexp.MustCompile("(?m)^\\| `([a-z_]+)` \\| (.*?) \\|")
)

type schemaProperty struct {
	Default json.RawMessage `json:"default"`
}

type toolSchema struct {
	Properties map[string]schemaProperty `json:"properties"`
}

// registeredTools reads the names and argument schemas the server really registers.
func registeredTools(t *testing.T) map[string]toolSchema {
	t.Helper()
	cs := connectTo(t, New(time.Now, log.New(io.Discard, "", 0), nil))
	res, err := cs.ListTools(context.Background(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	out := make(map[string]toolSchema, len(res.Tools))
	for _, tool := range res.Tools {
		raw, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatalf("schema of %s: %v", tool.Name, err)
		}
		var s toolSchema
		if err := json.Unmarshal(raw, &s); err != nil {
			t.Fatalf("schema of %s: %v", tool.Name, err)
		}
		out[tool.Name] = s
	}
	return out
}

// toolSections returns the text under each "#### `name`" heading, up to the next heading of any level.
// It also returns every such heading's name, so a section for a tool that is not registered can fail.
func toolSections(doc string) (map[string][]string, []string) {
	sections := map[string][]string{}
	var names []string
	heads := headingLine.FindAllStringSubmatchIndex(doc, -1)
	for i, h := range heads {
		m := toolHeading.FindStringSubmatch(doc[h[0]:h[1]])
		if m == nil {
			continue
		}
		end := len(doc)
		if i+1 < len(heads) {
			end = heads[i+1][0]
		}
		names = append(names, m[1])
		sections[m[1]] = append(sections[m[1]], doc[h[1]:end])
	}
	return sections, names
}

func readDoc(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

// TestConnectorDocsListEveryTool fails when the configuration doc lacks a registered tool, an argument of
// one, or its default, and when it describes a tool or an argument that no tool has.
func TestConnectorDocsListEveryTool(t *testing.T) {
	tools := registeredTools(t)
	sections, headings := toolSections(readDoc(t, configurationDoc))

	for _, name := range headings {
		if _, ok := tools[name]; !ok {
			t.Errorf("section %q describes no registered tool", name)
		}
	}
	for name, schema := range tools {
		found := sections[name]
		if len(found) != 1 {
			t.Errorf("%s: want one section, found %d", name, len(found))
			continue
		}
		section := found[0]
		rows := map[string]string{}
		for _, m := range argRow.FindAllStringSubmatch(section, -1) {
			rows[m[1]] = m[2]
		}
		for arg := range rows {
			if _, ok := schema.Properties[arg]; !ok {
				t.Errorf("%s: section lists argument %q, which the tool does not take", name, arg)
			}
		}
		for arg, prop := range schema.Properties {
			cell, ok := rows[arg]
			if !ok {
				t.Errorf("%s: section lacks argument %q", name, arg)
				continue
			}
			if want, ok := describedDefaults[name][arg]; ok {
				if !strings.Contains(cell, want) {
					t.Errorf("%s: %q default %q does not say %q", name, arg, cell, want)
				}
				continue
			}
			if prop.Default != nil {
				var value string
				if err := json.Unmarshal(prop.Default, &value); err != nil {
					t.Fatalf("%s: default of %q: %v", name, arg, err)
				}
				if !strings.Contains(cell, "`"+value+"`") {
					t.Errorf("%s: %q default %q lacks `%s`", name, arg, cell, value)
				}
				continue
			}
			if !strings.Contains(cell, "none") {
				t.Errorf("%s: %q has no default, so its default cell %q must say none", name, arg, cell)
			}
		}
		for _, want := range describedRules[name] {
			if !strings.Contains(section, want) {
				t.Errorf("%s: section lacks %q", name, want)
			}
		}
	}
}

// stopsAtRule are the phrases one line of the review must hold together: the field and the table it
// comes from, the day it is checked against, and the instruction itself.
var stopsAtRule = []string{"`data_stops_at` in `sync`", "the last day of the reviewed month", "may be missing its last days"}

// TestConnectorDocsMonthlyReviewStopsAtLastDay fails unless one line of the review names data_stops_at
// in sync, checks it against the last day of the reviewed month, and says the month may be incomplete.
func TestConnectorDocsMonthlyReviewStopsAtLastDay(t *testing.T) {
	for line := range strings.SplitSeq(readDoc(t, monthlyReviewDoc), "\n") {
		if slices.ContainsFunc(stopsAtRule, func(p string) bool { return !strings.Contains(line, p) }) {
			continue
		}
		return
	}
	t.Fatalf("no line of the review holds all of %q", stopsAtRule)
}
