package httpapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"investments-portfolio-manager/backend/internal/connector"
)

// mcpKeyWindow is a variable so the router test can shorten it.
var mcpKeyWindow = time.Minute

const (
	mcpTextUnauth     = "unauthorized"
	mcpTextNotAllowed = "method not allowed"
	mcpBearer         = "Bearer"
)

// newMCPHandler serves /mcp: the key gate, then the request limits, then the connector.
func newMCPHandler(keyHash string, logger *log.Logger, reader connector.Reader) http.Handler {
	return newMCPKeyGate(keyHash, mcpKeyWindow, logger, limitMCP(connector.New(time.Now, logger, reader), time.Now))
}

// mcpKeyGate is off with an empty hash, so every request gets 404. The body is
// not read until the key passes.
type mcpKeyGate struct {
	keyHash string
	window  time.Duration
	logger  *log.Logger
	next    http.Handler

	mu      sync.Mutex
	wrong   int
	pending bool
}

func newMCPKeyGate(keyHash string, window time.Duration, logger *log.Logger, next http.Handler) http.Handler {
	return &mcpKeyGate{keyHash: keyHash, window: window, logger: logger, next: next}
}

func (g *mcpKeyGate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if g.keyHash == "" {
		http.NotFound(w, r)
		return
	}
	if !g.keyMatches(r) {
		g.countWrong()
		writeMCPDetail(w, http.StatusUnauthorized, mcpTextUnauth)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeMCPDetail(w, http.StatusMethodNotAllowed, mcpTextNotAllowed)
		return
	}
	g.next.ServeHTTP(w, r)
}

// keyMatches reads only the Authorization header. An empty key never matches,
// even against the hash of an empty string.
func (g *mcpKeyGate) keyMatches(r *http.Request) bool {
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		return false
	}
	scheme, rest, ok := strings.Cut(values[0], " ")
	if !ok || !strings.EqualFold(scheme, mcpBearer) {
		return false
	}
	key := strings.TrimSpace(rest)
	if key == "" {
		return false
	}
	sum := sha256.Sum256([]byte(key))
	got := hex.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(got), []byte(g.keyHash)) == 1
}

// countWrong starts one timer per window; when it ends, one line gives the count.
func (g *mcpKeyGate) countWrong() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.wrong++
	if g.pending {
		return
	}
	g.pending = true
	time.AfterFunc(g.window, g.flush)
}

func (g *mcpKeyGate) flush() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.logger.Printf("mcp wrong key count=%d in the last %s", g.wrong, g.window)
	g.wrong = 0
	g.pending = false
}
