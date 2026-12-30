package connector

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// lockedBuffer lets the test read the log after a call while the server writes it.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *lockedBuffer) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf.Reset()
}

func connectTo(t *testing.T, handler http.Handler) *mcp.ClientSession {
	t.Helper()
	ts := httptest.NewServer(handler)
	t.Cleanup(ts.Close)
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: ts.URL}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func fixedClock(t *testing.T, value string) func() time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t.Fatalf("parse clock: %v", err)
	}
	return func() time.Time { return at }
}

func TestCheckConnectionReportsDateInBrazilTime(t *testing.T) {
	tests := []struct {
		name string
		now  string
		want string
	}{
		{"before brazilian midnight", "2026-12-28T02:59:59Z", "2026-12-27"},
		{"at brazilian midnight", "2026-12-28T03:00:00Z", "2026-12-28"},
		{"year end in brazil", "2027-01-01T02:59:59Z", "2026-12-31"},
		{"new year in brazil", "2027-01-01T03:00:00Z", "2027-01-01"},
		{"late afternoon on new year's eve", "2026-12-31T23:30:00Z", "2026-12-31"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cs := connectTo(t, New(fixedClock(t, tt.now), log.New(&lockedBuffer{}, "", 0), nil))
			res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: toolCheckConnection})
			if err != nil {
				t.Fatalf("call: %v", err)
			}
			if res.IsError {
				t.Fatalf("result is an error: %v", res.Content)
			}
			var got connectionStatus
			if err := json.Unmarshal([]byte(res.Content[0].(*mcp.TextContent).Text), &got); err != nil {
				t.Fatalf("decode result: %v", err)
			}
			if got.Status != statusConnected || got.Date != tt.want {
				t.Errorf("got %+v, want status %q date %q", got, statusConnected, tt.want)
			}
		})
	}
}

func TestEveryRegisteredToolIsReadOnly(t *testing.T) {
	cs := connectTo(t, New(fixedClock(t, "2026-12-28T12:00:00Z"), log.New(&lockedBuffer{}, "", 0), nil))
	list, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	if len(list.Tools) == 0 {
		t.Fatal("no tools registered")
	}
	for _, tl := range list.Tools {
		if tl.Annotations == nil || !tl.Annotations.ReadOnlyHint {
			t.Errorf("tool %q is not marked read-only", tl.Name)
		}
	}
}
