package httpapi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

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

// handleAccounts returns the synced Pluggy accounts. Only ?all=1 includes
// accounts of items no longer configured; any other value means the default.
// A database error answers 500 with a fixed text and is logged, so the
// response never carries SQLite text.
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
