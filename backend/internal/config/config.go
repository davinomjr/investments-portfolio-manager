package config

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Addr               string
	DatabaseURL        string
	ProjectRoot        string
	WorkerDir          string
	WorkerPython       string
	WorkerModule       string
	DataCacheDir       string
	DefaultUserID      int64
	AuthPassword       string
	AuthJWTSecret      string
	AuthJWTExpiry      time.Duration
	InsecureCookies    bool // Secure cookies unless AUTH_COOKIE_SECURE is a clear "false" or "0"; a typo keeps them Secure
	IBKRFlexToken      string
	IBKRFlexQueryID    string
	PluggyClientID     string
	PluggyClientSecret string
	PluggyItemIDs      []string
	PluggyBaseURL      string
	SyncTimes          string
	CORSOrigins        []string
	QuotesEnabled      bool
	QuotesProvider     string
	QuotesTTL          time.Duration
	QuotesHTTPTimeout  time.Duration
	QuotesConcurrency  int
	TesouroDiretoTTL   time.Duration
	MCPKeySHA256       string
	Cashflow           CashflowConfig
}

func Load() Config {
	cwd, _ := os.Getwd()
	projectRoot := filepath.Dir(cwd)
	workerPython := env("WORKER_PYTHON", defaultWorkerPython(projectRoot))
	cfg := Config{
		Addr:               env("ADDR", railwayAddr()),
		DatabaseURL:        env("DATABASE_URL", filepath.Join(projectRoot, "database", "portfolio.db")),
		ProjectRoot:        projectRoot,
		WorkerDir:          env("WORKER_DIR", filepath.Join(projectRoot, "worker")),
		WorkerPython:       workerPython,
		WorkerModule:       env("WORKER_MODULE", "app.main"),
		DataCacheDir:       env("DATA_CACHE_DIR", filepath.Join(projectRoot, "backend", "data-cache")),
		DefaultUserID:      1,
		AuthPassword:       os.Getenv("AUTH_PASSWORD"),
		AuthJWTSecret:      os.Getenv("AUTH_JWT_SECRET"),
		AuthJWTExpiry:      durationEnv("AUTH_JWT_EXPIRY", 168*time.Hour),
		InsecureCookies:    !boolEnv("AUTH_COOKIE_SECURE", true),
		IBKRFlexToken:      os.Getenv("IBKR_FLEX_TOKEN"),
		IBKRFlexQueryID:    os.Getenv("IBKR_FLEX_QUERY_ID"),
		PluggyClientID:     os.Getenv("PLUGGY_CLIENT_ID"),
		PluggyClientSecret: os.Getenv("PLUGGY_CLIENT_SECRET"),
		PluggyItemIDs:      parseCORSOrigins(os.Getenv("PLUGGY_ITEM_IDS")),
		PluggyBaseURL:      os.Getenv("PLUGGY_BASE_URL"),
		SyncTimes:          os.Getenv("SYNC_TIMES"),
		CORSOrigins:        parseCORSOrigins(env("CORS_ORIGINS", "http://localhost:3000,http://127.0.0.1:3000")),
		QuotesEnabled:      boolEnv("QUOTES_ENABLED", true),
		QuotesProvider:     env("QUOTES_PROVIDER", "yahoo"),
		QuotesTTL:          durationEnv("QUOTES_TTL", 60*time.Second),
		QuotesHTTPTimeout:  durationEnv("QUOTES_HTTP_TIMEOUT", 5*time.Second),
		QuotesConcurrency:  intEnv("QUOTES_CONCURRENCY", 8),
		TesouroDiretoTTL:   durationEnv("TESOURO_DIRETO_TTL", 6*time.Hour),
	}
	return cfg
}

var errSessionSecretShort = errors.New("AUTH_JWT_SECRET is missing or shorter than 32 bytes")

// CheckSessionSecret counts bytes and does not trim: the value is the signing key, and a trimmed
// copy would sign and check with a different key than the one existing sessions were issued with.
func CheckSessionSecret(secret string) error {
	if len(secret) < 32 {
		return errSessionSecretShort
	}
	return nil
}

// railwayAddr returns the listen address, respecting Railway's injected PORT env var.
func railwayAddr() string {
	if port := os.Getenv("PORT"); port != "" {
		return "0.0.0.0:" + port
	}
	return "127.0.0.1:8000"
}

func env(key, fallback string) string {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	return value
}

func boolEnv(key string, fallback bool) bool {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	switch value {
	case "1", "true", "TRUE", "yes", "YES", "on", "ON":
		return true
	case "0", "false", "FALSE", "no", "NO", "off", "OFF":
		return false
	default:
		return fallback
	}
}

func intEnv(key string, fallback int) int {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func durationEnv(key string, fallback time.Duration) time.Duration {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func parseCORSOrigins(raw string) []string {
	parts := strings.Split(raw, ",")
	origins := make([]string, 0, len(parts))
	for _, p := range parts {
		if o := strings.TrimSpace(p); o != "" {
			origins = append(origins, o)
		}
	}
	return origins
}

func defaultWorkerPython(projectRoot string) string {
	candidates := []string{
		filepath.Join(projectRoot, ".venv", "bin", "python"),
		filepath.Join(projectRoot, ".venv", "bin", "python3"),
		filepath.Join(projectRoot, "worker", ".venv", "bin", "python"),
		filepath.Join(projectRoot, "worker", ".venv", "bin", "python3"),
		filepath.Join(projectRoot, "backend-python", ".venv", "bin", "python"),
		filepath.Join(projectRoot, "backend-python", ".venv", "bin", "python3"),
	}
	for _, candidate := range candidates {
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return "python3"
}
