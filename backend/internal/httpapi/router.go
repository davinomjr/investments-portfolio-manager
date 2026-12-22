package httpapi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"investments-portfolio-manager/backend/internal/auth"
	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/services"
	"golang.org/x/crypto/bcrypt"
)

type Server struct {
	Service *services.Service
	Config  config.Config
}

func New(svc *services.Service, cfg config.Config) http.Handler {
	server := &Server{Service: svc, Config: cfg}
	mux := http.NewServeMux()

	// Unauthenticated routes
	mux.HandleFunc("GET /health", server.handleHealth)
	mux.HandleFunc("POST /auth/login", server.handleLogin)
	mux.HandleFunc("POST /auth/logout", server.handleLogout)

	// Authenticated routes
	authed := http.NewServeMux()
	authed.HandleFunc("GET /portfolio", server.handlePortfolio)
	authed.HandleFunc("GET /portfolio/history", server.handlePortfolioHistory)
	authed.HandleFunc("GET /positions", server.handlePositions)
	authed.HandleFunc("PATCH /positions/visibility", server.handleSetPositionsVisibility)
	authed.HandleFunc("PATCH /positions/{ticker}/avg-price", server.handleSetAvgPrice)
	authed.HandleFunc("GET /positions/removed", server.handleRemovedPositions)
	authed.HandleFunc("POST /positions/{ticker}/restore", server.handleRestorePosition)
	authed.HandleFunc("POST /positions/{ticker}/dismiss-removed", server.handleDismissRemovedPosition)
	authed.HandleFunc("DELETE /positions/{ticker}", server.handleRemovePosition)
	authed.HandleFunc("GET /stocks/latest-results", server.handleLatestResults)
	authed.HandleFunc("GET /stocks/{ticker}/sentiment", server.handleTickerSentiment)
	authed.HandleFunc("GET /fiis/latest-results", server.handleLatestFIIResults)
	authed.HandleFunc("GET /portfolio/monte-carlo", server.handleMonteCarlo)
	authed.HandleFunc("GET /portfolio/import-jobs/latest", server.handleGetLatestImportJob)
	authed.HandleFunc("POST /portfolio/import-ibkr", server.handleImportIBKR)
	authed.HandleFunc("POST /portfolio/import-pluggy", server.handleImportPluggy)
	authed.HandleFunc("POST /portfolio/import-pluggy-accounts", server.handleImportPluggyAccounts)
	authed.HandleFunc("GET /portfolio/pluggy/preview", server.handlePluggyPreview)
	authed.HandleFunc("GET /accounts", server.handleAccounts)
	authed.HandleFunc("GET /transactions", server.handleTransactions)
	authed.HandleFunc("GET /cashflow/summary", server.handleCashflowSummary)
	authed.HandleFunc("GET /cashflow/transactions", server.handleCashflowTransactions)
	authed.HandleFunc("GET /cashflow/review", server.handleCashflowReview)
	authed.HandleFunc("GET /cashflow/search", server.handleCashflowSearch)
	authed.HandleFunc("PATCH /transactions/{id}/override", server.handleCashflowOverride)

	// Mount authed routes under main mux with auth middleware
	mux.Handle("/", server.withAuth(authed))

	return withCORS(mux, cfg.CORSOrigins)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(s.Config.AuthPassword), []byte(body.Password)); err != nil {
		writeErr(w, "invalid password", http.StatusUnauthorized)
		return
	}
	token, err := auth.GenerateToken(s.Config.AuthJWTSecret, s.Config.DefaultUserID, s.Config.AuthJWTExpiry)
	if err != nil {
		writeErr(w, "failed to generate token", http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "auth_token",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   int(s.Config.AuthJWTExpiry.Seconds()),
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     "auth_token",
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) withAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("auth_token")
		if err != nil {
			writeErr(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if _, err := auth.ValidateToken(s.Config.AuthJWTSecret, cookie.Value); err != nil {
			writeErr(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handlePortfolio(w http.ResponseWriter, r *http.Request) {
	resp, err := s.Service.GetPortfolio(r.Context())
	writeJSON(w, resp, err, http.StatusOK)
}

func (s *Server) handlePortfolioHistory(w http.ResponseWriter, r *http.Request) {
	days := 0
	if raw := r.URL.Query().Get("days"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			writeErr(w, "days must be a non-negative integer", http.StatusBadRequest)
			return
		}
		days = n
	}
	resp, err := s.Service.GetPortfolioHistory(r.Context(), days)
	writeJSON(w, resp, err, http.StatusOK)
}

func (s *Server) handlePositions(w http.ResponseWriter, r *http.Request) {
	resp, err := s.Service.GetPositions(r.Context())
	writeJSON(w, resp, err, http.StatusOK)
}

func (s *Server) handleSetPositionsVisibility(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Visible bool `json:"visible"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if err := s.Service.SetPositionsVisibility(r.Context(), body.Visible); err != nil {
		writeErr(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleLatestResults(w http.ResponseWriter, r *http.Request) {
	resp, err := s.Service.GetLatestQuarterlyResults(r.Context())
	writeJSON(w, resp, err, http.StatusOK)
}

func (s *Server) handleTickerSentiment(w http.ResponseWriter, r *http.Request) {
	ticker := r.PathValue("ticker")
	sentiment, err := s.Service.GetTickerSentiment(r.Context(), ticker)
	if err != nil {
		writeErr(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if sentiment == nil {
		writeErr(w, "ticker not found", http.StatusNotFound)
		return
	}
	writeJSON(w, sentiment, nil, http.StatusOK)
}

func (s *Server) handleLatestFIIResults(w http.ResponseWriter, r *http.Request) {
	resp, err := s.Service.GetLatestFIIResults(r.Context())
	writeJSON(w, resp, err, http.StatusOK)
}

func (s *Server) handleMonteCarlo(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	params := services.ParseMonteCarloParams(
		query.Get("years"),
		query.Get("simulations"),
		query.Get("expected_return"),
		query.Get("volatility"),
	)
	resp, err := s.Service.GetMonteCarloSimulation(r.Context(), params)
	writeJSON(w, resp, err, http.StatusOK)
}

func (s *Server) handleGetLatestImportJob(w http.ResponseWriter, r *http.Request) {
	var sources []string
	if raw := r.URL.Query().Get("source"); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				sources = append(sources, trimmed)
			}
		}
	}
	resp, err := s.Service.GetLatestImportJob(r.Context(), sources)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, "no import jobs found", http.StatusNotFound)
			return
		}
		writeErr(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, resp, nil, http.StatusOK)
}

func (s *Server) handleImportIBKR(w http.ResponseWriter, r *http.Request) {
	resp, err := s.Service.ImportIBKR(r.Context())
	if err != nil {
		writeErr(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, resp, nil, http.StatusAccepted)
}

// handleSetAvgPrice stores a user-entered average price; {"avg_price": null}
// clears it so the next sync restores the source's value.
func (s *Server) handleSetAvgPrice(w http.ResponseWriter, r *http.Request) {
	var body struct {
		AvgPrice *float64 `json:"avg_price"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, "invalid request body", http.StatusBadRequest)
		return
	}
	err := s.Service.SetManualAvgPrice(r.Context(), r.PathValue("ticker"), body.AvgPrice)
	switch {
	case errors.Is(err, services.ErrPositionNotFound):
		writeErr(w, err.Error(), http.StatusNotFound)
	case err != nil:
		writeErr(w, err.Error(), http.StatusBadRequest)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// handleRemovedPositions lists recently held positions that are gone now.
func (s *Server) handleRemovedPositions(w http.ResponseWriter, r *http.Request) {
	resp, err := s.Service.RecentlyRemovedPositions(r.Context())
	writeJSON(w, resp, err, http.StatusOK)
}

// handleRestorePosition re-creates a removed position from its last snapshot.
func (s *Server) handleRestorePosition(w http.ResponseWriter, r *http.Request) {
	err := s.Service.RestorePosition(r.Context(), r.PathValue("ticker"))
	switch {
	case errors.Is(err, services.ErrPositionNotFound):
		writeErr(w, "no recent snapshot for this ticker", http.StatusNotFound)
	case errors.Is(err, services.ErrPositionExists):
		writeErr(w, err.Error(), http.StatusConflict)
	case err != nil:
		writeErr(w, err.Error(), http.StatusInternalServerError)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// handleDismissRemovedPosition hides a removed position the user won't restore.
func (s *Server) handleDismissRemovedPosition(w http.ResponseWriter, r *http.Request) {
	err := s.Service.DismissRemovedPosition(r.Context(), r.PathValue("ticker"))
	switch {
	case errors.Is(err, services.ErrPositionNotFound):
		writeErr(w, "not in the recently removed list", http.StatusNotFound)
	case err != nil:
		writeErr(w, err.Error(), http.StatusInternalServerError)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// handleRemovePosition deletes a held position on the user's request.
func (s *Server) handleRemovePosition(w http.ResponseWriter, r *http.Request) {
	err := s.Service.RemovePosition(r.Context(), r.PathValue("ticker"))
	switch {
	case errors.Is(err, services.ErrPositionNotFound):
		writeErr(w, "position not found", http.StatusNotFound)
	case err != nil:
		writeErr(w, err.Error(), http.StatusInternalServerError)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) handleImportPluggy(w http.ResponseWriter, r *http.Request) {
	resp, err := s.Service.ImportPluggy(r.Context())
	if err != nil {
		writeErr(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, resp, nil, http.StatusAccepted)
}

// handleImportPluggyAccounts starts the Pluggy accounts sync: 202 with the
// job, 409 while a fresh accounts job is running, 400 when not configured,
// and 500 with a fixed text for any other failure. The response never carries
// the underlying error text (it can name SQLite tables); the error is logged.
func (s *Server) handleImportPluggyAccounts(w http.ResponseWriter, r *http.Request) {
	resp, err := s.Service.ImportPluggyAccounts(r.Context())
	switch {
	case errors.Is(err, services.ErrPluggyAccountsRunning):
		writeErr(w, services.ErrPluggyAccountsRunning.Error(), http.StatusConflict)
	case errors.Is(err, services.ErrPluggyNotConfigured):
		writeErr(w, services.ErrPluggyNotConfigured.Error(), http.StatusBadRequest)
	case err != nil:
		log.Printf("pluggy accounts trigger: start failed: %v", err)
		writeErr(w, "could not start Pluggy accounts sync", http.StatusInternalServerError)
	default:
		writeJSON(w, resp, nil, http.StatusAccepted)
	}
}

// handleAccounts returns synced Pluggy accounts. Only ?all=1 includes
// unconfigured items; any other value means the default. A database error
// answers 500 with fixed text and is logged, so no SQLite text reaches the client.
func (s *Server) handleAccounts(w http.ResponseWriter, r *http.Request) {
	includeAll := r.URL.Query().Get("all") == "1"
	items, err := s.Service.ListPluggyAccounts(r.Context(), includeAll)
	if err != nil {
		log.Printf("accounts: list failed: %v", err)
		writeErr(w, "could not load accounts", http.StatusInternalServerError)
		return
	}
	writeJSON(w, models.AccountsResponse{Items: items}, nil, http.StatusOK)
}

// Page size limits for GET /transactions. page_size above the maximum is
// clamped to it; the response shows the clamped value.
const (
	defaultTransactionPageSize = 100
	maxTransactionPageSize     = 500
)

// handleTransactions returns one page of synced Pluggy transactions. Amounts
// are returned as stored: bank and card DEBIT rows have opposite signs. A bad
// parameter answers 400 with a fixed text that never echoes the value. A
// database error answers 500 with a fixed text and is logged, so the response
// never carries SQLite text.
func (s *Server) handleTransactions(w http.ResponseWriter, r *http.Request) {
	filter, message := parseTransactionFilter(r.URL.Query())
	if message != "" {
		writeErr(w, message, http.StatusBadRequest)
		return
	}
	items, total, err := s.Service.ListPluggyTransactions(r.Context(), filter)
	if err != nil {
		log.Printf("transactions: list failed: %v", err)
		writeErr(w, "could not load transactions", http.StatusInternalServerError)
		return
	}
	writeJSON(w, models.TransactionsResponse{
		Items:    items,
		Total:    total,
		Page:     filter.Page,
		PageSize: filter.PageSize,
	}, nil, http.StatusOK)
}

// parseTransactionFilter validates the GET /transactions query. It returns the
// fixed 400 text of the first invalid parameter, or "" when the query is valid.
// A present but empty parameter is invalid, except all, which counts only when
// it is exactly "1". An empty override can only come from storage, so it is
// treated as absent.
func parseTransactionFilter(q url.Values) (services.TransactionFilter, string) {
	f := services.TransactionFilter{
		IncludeAll: q.Get("all") == "1",
		Page:       1,
		PageSize:   defaultTransactionPageSize,
	}
	if q.Has("from") {
		if !isTransactionDate(q.Get("from")) {
			return f, "invalid from"
		}
		f.From = q.Get("from")
	}
	if q.Has("to") {
		if !isTransactionDate(q.Get("to")) {
			return f, "invalid to"
		}
		f.To = q.Get("to")
	}
	if f.From != "" && f.To != "" && f.From > f.To {
		return f, "from must not be after to"
	}
	if q.Has("page") {
		n, ok := parseUnsigned(q.Get("page"))
		if !ok || n < 1 {
			return f, "invalid page"
		}
		f.Page = n
	}
	if q.Has("page_size") {
		n, ok := parseUnsigned(q.Get("page_size"))
		if !ok || n < 1 {
			return f, "invalid page_size"
		}
		f.PageSize = min(n, maxTransactionPageSize)
	}
	if q.Has("account_id") {
		if q.Get("account_id") == "" {
			return f, "invalid account_id"
		}
		f.AccountID = q.Get("account_id")
	}
	if q.Has("category") {
		if q.Get("category") == "" {
			return f, "invalid category"
		}
		f.Category = q.Get("category")
	}
	if q.Has("status") {
		status, ok := normaliseTransactionStatus(q.Get("status"))
		if !ok {
			return f, "invalid status"
		}
		f.Status = status
	}
	return f, ""
}

// transactionDatePattern is the YYYY-MM-DD shape. time.Parse then rejects
// dates that do not exist, such as 2026-02-30.
var transactionDatePattern = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)

// isTransactionDate reports whether v is a real calendar date written exactly
// as YYYY-MM-DD.
func isTransactionDate(v string) bool {
	if !transactionDatePattern.MatchString(v) {
		return false
	}
	_, err := time.Parse("2006-01-02", v)
	return err == nil
}

// parseUnsigned parses a non-empty string of ASCII digits only, so "+5",
// "-5" and "" are rejected. A value above the int range saturates to
// math.MaxInt, so a very large page_size clamps and a very large page is
// simply past the end.
func parseUnsigned(v string) (int, bool) {
	if v == "" {
		return 0, false
	}
	n := 0
	for i := 0; i < len(v); i++ {
		c := v[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		digit := int(c - '0')
		if n > (math.MaxInt-digit)/10 {
			n = math.MaxInt
		} else {
			n = n*10 + digit
		}
	}
	return n, true
}

// normaliseTransactionStatus upper-cases status ASCII letters only and accepts
// POSTED or PENDING. Anything else reports false.
func normaliseTransactionStatus(v string) (string, bool) {
	upper := []byte(v)
	for i, c := range upper {
		if c >= 'a' && c <= 'z' {
			upper[i] = c - ('a' - 'A')
		}
	}
	switch s := string(upper); s {
	case "POSTED", "PENDING":
		return s, true
	}
	return "", false
}

// handlePluggyPreview returns mapped (and optionally raw) Pluggy positions
// without writing anything, for comparing against the B3 sync.
func (s *Server) handlePluggyPreview(w http.ResponseWriter, r *http.Request) {
	preview, err := s.Service.PreviewPluggy(r.Context(), r.URL.Query().Get("raw") == "1")
	if err != nil {
		writeErr(w, err.Error(), http.StatusBadGateway)
		return
	}
	writeJSON(w, preview, nil, http.StatusOK)
}

func withCORS(next http.Handler, allowedOrigins []string) http.Handler {
	allowed := make(map[string]bool, len(allowedOrigins))
	for _, o := range allowedOrigins {
		allowed[o] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if allowed[origin] {
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			if requestHeaders := r.Header.Get("Access-Control-Request-Headers"); requestHeaders != "" {
				w.Header().Set("Access-Control-Allow-Headers", requestHeaders)
			} else {
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
			}
			if requestMethod := r.Header.Get("Access-Control-Request-Method"); requestMethod != "" {
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, OPTIONS")
			} else {
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, OPTIONS")
			}
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, payload any, err error, status int) {
	if err != nil {
		writeErr(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeErr(w http.ResponseWriter, message string, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"detail": message})
}
