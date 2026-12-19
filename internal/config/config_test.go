package config

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseEnvLine(t *testing.T) {
	tests := []struct {
		name    string
		line    string
		wantK   string
		wantV   string
		wantOK  bool
	}{
		{name: "empty line", line: "", wantK: "", wantV: "", wantOK: false},
		{name: "comment line", line: "# this is comment", wantK: "", wantV: "", wantOK: false},
		{name: "comment with space", line: "   # comment", wantK: "", wantV: "", wantOK: false},
		{name: "simple key value", line: "KEY=value", wantK: "KEY", wantV: "value", wantOK: true},
		{name: "with spaces", line: "  KEY  =  value  ", wantK: "KEY", wantV: "value", wantOK: true},
		{name: "double quoted value", line: `KEY="hello world"`, wantK: "KEY", wantV: "hello world", wantOK: true},
		{name: "single quoted value", line: `KEY='single quoted'`, wantK: "KEY", wantV: "single quoted", wantOK: true},
		{name: "export prefix", line: "export PORT=9000", wantK: "PORT", wantV: "9000", wantOK: true},
		{name: "inline comment", line: "PORT=8080 # default port", wantK: "PORT", wantV: "8080", wantOK: true},
		{name: "url with equals", line: "URL=http://localhost:8090?a=1&b=2", wantK: "URL", wantV: "http://localhost:8090?a=1&b=2", wantOK: true},
		{name: "empty value", line: "POCKETBASE_TOKEN=", wantK: "POCKETBASE_TOKEN", wantV: "", wantOK: true},
		{name: "no equals", line: "INVALID_LINE", wantK: "", wantV: "", wantOK: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			k, v, ok := parseEnvLine(tt.line)
			if ok != tt.wantOK {
				t.Fatalf("parseEnvLine(%q) ok = %v, want %v", tt.line, ok, tt.wantOK)
			}
			if k != tt.wantK || v != tt.wantV {
				t.Errorf("parseEnvLine(%q) = (%q, %q), want (%q, %q)", tt.line, k, v, tt.wantK, tt.wantV)
			}
		})
	}
}

func TestLoadEnvFile(t *testing.T) {
	tmpDir := t.TempDir()
	envPath := filepath.Join(tmpDir, ".env.test")

	content := `
# Test env file
TEST_LOAD_A=alpha
TEST_LOAD_B="beta with spaces"
export TEST_LOAD_C=gamma
TEST_LOAD_D=delta # with comment
`
	if err := os.WriteFile(envPath, []byte(content), 0644); err != nil {
		t.Fatalf("failed to write temp file: %v", err)
	}

	// Pre-set one variable to verify existing process env is preserved
	t.Setenv("TEST_LOAD_A", "original")

	if err := loadEnvFile(envPath); err != nil {
		t.Fatalf("loadEnvFile failed: %v", err)
	}

	if got := os.Getenv("TEST_LOAD_A"); got != "original" {
		t.Errorf("expected TEST_LOAD_A to remain 'original', got %q", got)
	}
	if got := os.Getenv("TEST_LOAD_B"); got != "beta with spaces" {
		t.Errorf("expected TEST_LOAD_B to be 'beta with spaces', got %q", got)
	}
	if got := os.Getenv("TEST_LOAD_C"); got != "gamma" {
		t.Errorf("expected TEST_LOAD_C to be 'gamma', got %q", got)
	}
	if got := os.Getenv("TEST_LOAD_D"); got != "delta" {
		t.Errorf("expected TEST_LOAD_D to be 'delta', got %q", got)
	}
}

func TestConfigLoadAndAddress(t *testing.T) {
	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte("module test\n"), 0644); err != nil {
		t.Fatalf("failed to write go.mod marker: %v", err)
	}
	envContent := `
POCKETBASE_URL=http://10.0.0.5:8090
POCKETBASE_AUTH_IDENTITY=ci-user@example.com
POCKETBASE_AUTH_PASSWORD=ci-test-password
API_KEY=ci-test-api-key
`
	if err := os.WriteFile(filepath.Join(tmpDir, ".env"), []byte(envContent), 0644); err != nil {
		t.Fatalf("failed to write temp .env: %v", err)
	}

	// Isolate environment variables so neither local process env nor CI secrets interfere.
	for _, key := range []string{"POCKETBASE_URL", "POCKETBASE_AUTH_IDENTITY", "POCKETBASE_AUTH_PASSWORD", "API_KEY"} {
		prev, existed := os.LookupEnv(key)
		_ = os.Unsetenv(key)
		t.Cleanup(func() {
			if existed {
				_ = os.Setenv(key, prev)
			} else {
				_ = os.Unsetenv(key)
			}
		})
	}

	t.Chdir(tmpDir)

	cfg := Load()
	if cfg == nil {
		t.Fatal("Load returned nil")
	}

	if cfg.Address() != cfg.Host+":"+cfg.Port {
		t.Errorf("expected Address to be %s:%s, got %s", cfg.Host, cfg.Port, cfg.Address())
	}

	if cfg.PocketBaseURL != "http://10.0.0.5:8090" {
		t.Errorf("expected PocketBaseURL to be loaded from .env, got %s", cfg.PocketBaseURL)
	}
	if cfg.PocketBaseAuthIdentity != "ci-user@example.com" {
		t.Errorf("expected PocketBaseAuthIdentity to be loaded from .env, got %s", cfg.PocketBaseAuthIdentity)
	}
	if cfg.PocketBaseAuthPassword != "ci-test-password" {
		t.Errorf("expected PocketBaseAuthPassword to be loaded from .env, got %s", cfg.PocketBaseAuthPassword)
	}
	if cfg.APIKey != "ci-test-api-key" {
		t.Errorf("expected APIKey to be loaded from .env, got %s", cfg.APIKey)
	}
}

func TestHelpers(t *testing.T) {
	t.Run("parseLogLevel", func(t *testing.T) {
		if parseLogLevel("debug") != slog.LevelDebug {
			t.Errorf("expected debug")
		}
		if parseLogLevel("WARN") != slog.LevelWarn {
			t.Errorf("expected warn")
		}
		if parseLogLevel("warning") != slog.LevelWarn {
			t.Errorf("expected warn")
		}
		if parseLogLevel("ERROR") != slog.LevelError {
			t.Errorf("expected error")
		}
		if parseLogLevel("unknown") != slog.LevelInfo {
			t.Errorf("expected info fallback")
		}
	})

	t.Run("parseCSV", func(t *testing.T) {
		res := parseCSV("a, b, c ,, d")
		if len(res) != 4 || res[0] != "a" || res[1] != "b" || res[2] != "c" || res[3] != "d" {
			t.Errorf("unexpected csv parse: %v", res)
		}
	})

	t.Run("IsProduction", func(t *testing.T) {
		cfgDev := &Config{Env: "development"}
		if cfgDev.IsProduction() {
			t.Errorf("expected development to not be production")
		}
		cfgProd := &Config{Env: "PRODUCTION"}
		if !cfgProd.IsProduction() {
			t.Errorf("expected PRODUCTION to be production")
		}
	})

	t.Run("getEnvDuration", func(t *testing.T) {
		t.Setenv("TEST_DURATION_VAR", "30s")
		d := getEnvDuration("TEST_DURATION_VAR", 5*time.Second)
		if d != 30*time.Second {
			t.Errorf("expected 30s, got %v", d)
		}

		t.Setenv("TEST_DURATION_INVALID", "not-a-duration")
		dDef := getEnvDuration("TEST_DURATION_INVALID", 5*time.Second)
		if dDef != 5*time.Second {
			t.Errorf("expected fallback 5s, got %v", dDef)
		}
	})

	t.Run("getEnvFloat", func(t *testing.T) {
		t.Setenv("TEST_FLOAT_VAR", "42.5")
		f := getEnvFloat("TEST_FLOAT_VAR", 10.0)
		if f != 42.5 {
			t.Errorf("expected 42.5, got %v", f)
		}
	})

	t.Run("getEnvInt", func(t *testing.T) {
		t.Setenv("TEST_INT_VAR", "55")
		i := getEnvInt("TEST_INT_VAR", 10)
		if i != 55 {
			t.Errorf("expected 55, got %v", i)
		}
	})

	t.Run("APIKey loaded from env", func(t *testing.T) {
		t.Setenv("API_KEY", "  secret-test-key  ")
		cfg := Load()
		if cfg.APIKey != "secret-test-key" {
			t.Errorf("expected trimmed APIKey 'secret-test-key', got %q", cfg.APIKey)
		}
	})
}
