package connector

import (
	"context"
	"log"
	"strings"
	"testing"
)

// A tool with no arguments must say so, or an agent may make some up.
func TestMCPCashFlowDescriptionsSayNoArguments(t *testing.T) {
	cs := connectTo(t, New(fixedClock(t, "2026-12-28T12:00:00Z"), log.New(&lockedBuffer{}, "", 0), nil))
	list, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	listed := map[string]string{}
	for _, tl := range list.Tools {
		listed[tl.Name] = tl.Description
	}
	for _, name := range []string{toolCashFlowOverview, toolSpendingByCategory} {
		if !strings.Contains(listed[name], "Takes no arguments.") {
			t.Errorf("description of %s does not say it takes no arguments: %q", name, listed[name])
		}
	}
}
