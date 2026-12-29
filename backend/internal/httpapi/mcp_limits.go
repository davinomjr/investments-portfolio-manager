package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	mcpMaxRequests   = 300
	mcpWindow        = time.Minute
	mcpMaxBody       = 64 << 10
	mcpVersionHeader = "MCP-Protocol-Version"
	mcpContentJSON   = "application/json"
	mcpTextTooMany   = "too many requests; try again later"
	mcpTextTooLarge  = "the request body is too large"
	mcpTextBatch     = "batch requests are not accepted"
	mcpTextRead      = "the request could not be read"
	mcpTextInternal  = "the connector failed; try again later"
	mcpTextRefused   = "the request was refused"
)

// mcpSupportedVersions is the SDK's own list, newest first, so an upgrade moves it too.
var mcpSupportedVersions = mcp.SupportedProtocolVersions()

// mcpDateShape is the only form of a requested version that is echoed back.
var mcpDateShape = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// mcpCodeText replaces the SDK's wording for each JSON-RPC error code it sends.
var mcpCodeText = map[int64]string{
	jsonrpc.CodeParseError:             "the request is not valid JSON",
	jsonrpc.CodeInvalidRequest:         "the request is not valid",
	jsonrpc.CodeMethodNotFound:         "unknown method",
	jsonrpc.CodeInvalidParams:          "the parameters are not valid",
	mcp.CodeHeaderMismatch:             "the headers do not match the request",
	mcp.CodeUnsupportedProtocolVersion: "unsupported protocol version",
}

// mcpWindowLimit is a sliding window: a refused request is not recorded.
type mcpWindowLimit struct {
	mu    sync.Mutex
	now   func() time.Time
	calls []time.Time
}

// take records the request if the window has room; otherwise it returns the whole seconds to wait.
func (l *mcpWindowLimit) take() (bool, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	kept := l.calls[:0]
	for _, t := range l.calls {
		if now.Sub(t) < mcpWindow {
			kept = append(kept, t)
		}
	}
	l.calls = kept
	if len(l.calls) < mcpMaxRequests {
		l.calls = append(l.calls, now)
		return true, 0
	}
	wait := int(math.Ceil(l.calls[0].Add(mcpWindow).Sub(now).Seconds()))
	return false, max(wait, 1)
}

// limitMCP applies the request cap, the body cap and the batch refusal, and
// replaces the answer of next with fixed texts, so no client text is echoed.
func limitMCP(next http.Handler, now func() time.Time) http.Handler {
	limit := &mcpWindowLimit{now: now}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ok, wait := limit.take(); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(wait))
			writeMCPDetail(w, http.StatusTooManyRequests, mcpTextTooMany)
			return
		}
		// Read here, not through the SDK, so the proxy can pass the 413 on.
		body, err := io.ReadAll(io.LimitReader(r.Body, mcpMaxBody+1))
		if err != nil {
			writeMCPDetail(w, http.StatusBadRequest, mcpTextRead)
			return
		}
		if len(body) > mcpMaxBody {
			writeMCPDetail(w, http.StatusRequestEntityTooLarge, mcpTextTooLarge)
			return
		}
		if trimmed := bytes.TrimLeft(body, " \t\r\n"); len(trimmed) > 0 && trimmed[0] == '[' {
			writeMCPDetail(w, http.StatusBadRequest, mcpTextBatch)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		buf := &mcpBuffer{header: http.Header{}}
		next.ServeHTTP(buf, r)
		buf.writeTo(w, r)
	})
}

// mcpBuffer holds the answer of the SDK until it can be checked.
type mcpBuffer struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (b *mcpBuffer) Header() http.Header { return b.header }

func (b *mcpBuffer) WriteHeader(code int) {
	if b.status == 0 {
		b.status = code
	}
}

func (b *mcpBuffer) Write(p []byte) (int, error) {
	b.WriteHeader(http.StatusOK)
	return b.body.Write(p)
}

// writeTo sends an empty answer unchanged and rewrites everything else.
func (b *mcpBuffer) writeTo(w http.ResponseWriter, r *http.Request) {
	status := b.status
	if status == 0 {
		status = http.StatusOK
	}
	if b.body.Len() == 0 {
		copyMCPHeader(w.Header(), b.header)
		w.WriteHeader(status)
		return
	}
	var msg struct {
		ID    json.RawMessage `json:"id"`
		Error *struct {
			Code int64           `json:"code"`
			Data json.RawMessage `json:"data"`
		} `json:"error"`
	}
	isJSON := strings.HasPrefix(b.header.Get("Content-Type"), mcpContentJSON)
	if !isJSON || json.Unmarshal(b.body.Bytes(), &msg) != nil {
		b.writePlain(w, r, status)
		return
	}
	if msg.Error == nil {
		copyMCPHeader(w.Header(), b.header)
		w.WriteHeader(status)
		_, _ = w.Write(b.body.Bytes())
		return
	}
	requested := ""
	if msg.Error.Code == mcp.CodeUnsupportedProtocolVersion {
		var data mcp.UnsupportedProtocolVersionData
		_ = json.Unmarshal(msg.Error.Data, &data)
		requested = data.Requested
	}
	writeMCPRPCError(w, status, msg.ID, msg.Error.Code, requested)
}

// writePlain handles an answer that is not JSON: an unknown protocol version
// in the header gets the same JSON-RPC error as one in the body.
func (b *mcpBuffer) writePlain(w http.ResponseWriter, r *http.Request, status int) {
	if v := r.Header.Get(mcpVersionHeader); status == http.StatusBadRequest && v != "" && !slices.Contains(mcpSupportedVersions, v) {
		writeMCPRPCError(w, status, nil, mcp.CodeUnsupportedProtocolVersion, v)
		return
	}
	switch {
	case status < 400:
		writeMCPDetail(w, http.StatusInternalServerError, mcpTextInternal)
	case status >= 500:
		writeMCPDetail(w, status, mcpTextInternal)
	default:
		writeMCPDetail(w, status, strings.ToLower(http.StatusText(status)))
	}
}

// writeMCPRPCError keeps the id and code. The unsupported-version data is
// built here; requested is echoed only when it has the date shape.
func writeMCPRPCError(w http.ResponseWriter, status int, id json.RawMessage, code int64, requested string) {
	text, known := mcpCodeText[code]
	if !known {
		text = mcpTextRefused
	}
	rpcErr := struct {
		Code    int64  `json:"code"`
		Message string `json:"message"`
		Data    any    `json:"data,omitempty"`
	}{Code: code, Message: text}
	if code == mcp.CodeUnsupportedProtocolVersion {
		data := struct {
			Supported []string `json:"supported"`
			Requested string   `json:"requested,omitempty"`
		}{Supported: mcpSupportedVersions}
		if mcpDateShape.MatchString(requested) {
			data.Requested = requested
		}
		rpcErr.Data = data
	}
	writeMCPJSON(w, status, map[string]any{"jsonrpc": "2.0", "id": id, "error": rpcErr})
}

func writeMCPDetail(w http.ResponseWriter, status int, text string) {
	writeMCPJSON(w, status, map[string]string{"detail": text})
}

func writeMCPJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", mcpContentJSON)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func copyMCPHeader(dst, src http.Header) {
	for k, v := range src {
		dst[k] = v
	}
}
