package config

import (
	"bufio"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config holds all configuration values for the server and services.
type Config struct {
	Host                     string
	Port                     string
	Env                      string
	LogLevel                 slog.Level
	ReadTimeout              time.Duration
	WriteTimeout             time.Duration
	IdleTimeout              time.Duration
	ShutdownTimeout          time.Duration
	CORSAllowedOrigins       []string
	RateLimitRPS             float64
	RateLimitBurst           int
	APIKey                   string
	PocketBaseURL            string
	PocketBaseToken          string
	PocketBaseTimeout        time.Duration
	PocketBaseAuthIdentity   string
	PocketBaseAuthPassword   string
	PocketBaseAuthCollection string
}

// Load loads configuration from environment variables (and optional .env / .env.local files)
// with sensible fallback defaults.
func Load() *Config {
	loadEnvFiles()

	return &Config{
		Host:                     getEnv("SERVER_HOST", "0.0.0.0"),
		Port:                     getEnv("PORT", getEnv("SERVER_PORT", "8080")),
		Env:                      getEnv("APP_ENV", "development"),
		LogLevel:                 parseLogLevel(getEnv("LOG_LEVEL", "info")),
		ReadTimeout:              getEnvDuration("SERVER_READ_TIMEOUT", 10*time.Second),
		WriteTimeout:             getEnvDuration("SERVER_WRITE_TIMEOUT", 15*time.Second),
		IdleTimeout:              getEnvDuration("SERVER_IDLE_TIMEOUT", 60*time.Second),
		ShutdownTimeout:          getEnvDuration("SERVER_SHUTDOWN_TIMEOUT", 10*time.Second),
		CORSAllowedOrigins:       parseCSV(getEnv("CORS_ALLOWED_ORIGINS", "*")),
		RateLimitRPS:             getEnvFloat("RATE_LIMIT_RPS", 100),
		RateLimitBurst:           getEnvInt("RATE_LIMIT_BURST", 200),
		APIKey:                   getEnv("API_KEY", ""),
		PocketBaseURL:            getEnv("POCKETBASE_URL", "http://127.0.0.1:8090"),
		PocketBaseToken:          getEnv("POCKETBASE_TOKEN", ""),
		PocketBaseTimeout:        getEnvDuration("POCKETBASE_TIMEOUT", 5*time.Second),
		PocketBaseAuthIdentity:   getEnv("POCKETBASE_AUTH_IDENTITY", ""),
		PocketBaseAuthPassword:   getEnv("POCKETBASE_AUTH_PASSWORD", ""),
		PocketBaseAuthCollection: getEnv("POCKETBASE_AUTH_COLLECTION", "users"),
	}
}

// Address returns the combined host:port string.
func (c *Config) Address() string {
	return c.Host + ":" + c.Port
}

// IsProduction returns true if running in production mode.
func (c *Config) IsProduction() bool {
	return strings.ToLower(c.Env) == "production"
}

// loadEnvFiles loads environment variables from .env.local and .env files if present.
// .env.local takes precedence over .env, but variables already defined in the OS environment are never overwritten.
func loadEnvFiles() {
	for _, name := range []string{".env.local", ".env"} {
		filePath := findEnvFile(name)
		if filePath != "" {
			_ = loadEnvFile(filePath)
		}
	}
}

// findEnvFile searches for the specified filename starting from the current working directory
// and traversing up to the project root (where go.mod resides).
func findEnvFile(filename string) string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}

	for i := 0; i < 5; i++ {
		target := filepath.Join(dir, filename)
		if fi, err := os.Stat(target); err == nil && !fi.IsDir() {
			return target
		}
		if fi, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil && !fi.IsDir() {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

// loadEnvFile parses the key-value pairs from an env file and sets unset environment variables.
func loadEnvFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		k, v, ok := parseEnvLine(scanner.Text())
		if !ok {
			continue
		}
		if _, exists := os.LookupEnv(k); !exists {
			_ = os.Setenv(k, v)
		}
	}
	return scanner.Err()
}

// parseEnvLine parses a single line from an env file.
func parseEnvLine(line string) (key, val string, ok bool) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", false
	}

	line = strings.TrimPrefix(line, "export ")
	line = strings.TrimSpace(line)

	k, v, found := strings.Cut(line, "=")
	if !found {
		return "", "", false
	}

	k = strings.TrimSpace(k)
	if k == "" {
		return "", "", false
	}

	v = strings.TrimSpace(v)
	if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
		v = v[1 : len(v)-1]
	} else if idx := strings.Index(v, " #"); idx != -1 {
		v = strings.TrimSpace(v[:idx])
	}

	return k, v, true
}

func getEnv(key, defaultVal string) string {
	if val, ok := os.LookupEnv(key); ok && strings.TrimSpace(val) != "" {
		return strings.TrimSpace(val)
	}
	return defaultVal
}

func getEnvInt(key string, defaultVal int) int {
	if val, ok := os.LookupEnv(key); ok {
		if parsed, err := strconv.Atoi(strings.TrimSpace(val)); err == nil {
			return parsed
		}
	}
	return defaultVal
}

func getEnvFloat(key string, defaultVal float64) float64 {
	if val, ok := os.LookupEnv(key); ok {
		if parsed, err := strconv.ParseFloat(strings.TrimSpace(val), 64); err == nil {
			return parsed
		}
	}
	return defaultVal
}

func getEnvDuration(key string, defaultVal time.Duration) time.Duration {
	if val, ok := os.LookupEnv(key); ok {
		if parsed, err := time.ParseDuration(strings.TrimSpace(val)); err == nil {
			return parsed
		}
	}
	return defaultVal
}

func parseCSV(val string) []string {
	parts := strings.Split(val, ",")
	res := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			res = append(res, trimmed)
		}
	}
	return res
}

func parseLogLevel(level string) slog.Level {
	switch strings.ToLower(level) {
	case "debug":
		return slog.LevelDebug
	case "info":
		return slog.LevelInfo
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
