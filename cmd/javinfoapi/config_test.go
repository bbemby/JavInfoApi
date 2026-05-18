package main

import (
	"strings"
	"testing"
)

func TestConfigValidateRequiresAdminTokenInProduction(t *testing.T) {
	cfg := Config{AppEnv: "production"}
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "SUPPLEMENT_ADMIN_TOKEN") {
		t.Fatalf("Validate() error = %v, want missing admin token error", err)
	}
}

func TestConfigValidateRequiresAdminTokenForProductionPprof(t *testing.T) {
	cfg := Config{AppEnv: "production", EnablePprof: true}
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "ENABLE_PPROF") {
		t.Fatalf("Validate() error = %v, want pprof admin token error", err)
	}
}

func TestConfigValidateAllowsNonProductionWithoutAdminToken(t *testing.T) {
	cfg := Config{AppEnv: "development", EnablePprof: true}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() error = %v, want nil for non-production", err)
	}
}

func TestConfigValidateAllowsProductionWithAdminToken(t *testing.T) {
	cfg := Config{AppEnv: " production ", SupplementAdminToken: "secret", EnablePprof: true}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() error = %v, want nil with production token", err)
	}
}

func TestGetEnvListTrimsAndDropsBlankValues(t *testing.T) {
	t.Setenv("CORS_ALLOW_ORIGINS", " https://a.test, ,https://b.test ")
	got := getEnvList("CORS_ALLOW_ORIGINS")
	want := []string{"https://a.test", "https://b.test"}
	if len(got) != len(want) {
		t.Fatalf("origins = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("origins[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestGetEnvIntRejectsOutOfInt32RangeValues(t *testing.T) {
	t.Setenv("DB_MAX_CONN", "2147483648")
	if got := getEnvInt("DB_MAX_CONN", 20); got != 20 {
		t.Fatalf("getEnvInt() = %d, want default for overflow", got)
	}

	t.Setenv("DB_MAX_CONN", "-2147483649")
	if got := getEnvInt("DB_MAX_CONN", 20); got != 20 {
		t.Fatalf("getEnvInt() = %d, want default for underflow", got)
	}
}

func TestLoadConfigReadsSourceProxyURL(t *testing.T) {
	t.Setenv("JAVINFO_SOURCE_PROXY_URL", " http://127.0.0.1:1082 ")
	t.Setenv("SOURCE_PROXY_URL", "http://fallback.test:1080")

	cfg := loadConfig()

	if cfg.SourceProxyURL != "http://127.0.0.1:1082" {
		t.Fatalf("SourceProxyURL = %q", cfg.SourceProxyURL)
	}
}

func TestConfigureRuntimeFromConfigAppliesConfiguredSourceProxy(t *testing.T) {
	restore := setSourceProxyURLForTest("")
	defer restore()

	configureRuntimeFromConfig(Config{
		CacheTTLSeconds: 300,
		SourceProxyURL:  "http://proxy.test:1080",
	})

	if got := getSourceProxyURL(); got != "http://proxy.test:1080" {
		t.Fatalf("source proxy url = %q", got)
	}
}
