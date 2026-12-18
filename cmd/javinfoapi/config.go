package main

import (
	"errors"
	"os"
	"strconv"
	"strings"
)

// Config holds all configuration.
type Config struct {
	AppEnv               string
	DBHost               string
	DBPort               string
	DBUser               string
	DBPassword           string
	DBName               string
	DBMaxConn            int32
	DBMinConn            int32
	ServerHost           string
	ServerPort           string
	SupplementAdminToken string
	RequestSlowLogMs     int32
	EnablePprof          bool
	CacheTTLSeconds      int32
	CORSAllowOrigins     []string
	SourceProxyURL       string
	CFSolverURL          string
	MagnetsEnabled       bool
	SukebeiBaseURL       string
	JavdbCliBin          string
	MagnetCacheTTLSeconds int32
	JavbusMagnetsEnabled bool
	JavbusBaseURL        string
	JavbusCookieFile     string
	JavbusQuizFile       string
	JavbusDVCookie       string
}

func loadConfig() Config {
	return Config{
		AppEnv:               getEnv("APP_ENV", "development"),
		DBHost:               getEnv("DB_HOST", "localhost"),
		DBPort:               getEnv("DB_PORT", "5432"),
		DBUser:               getEnv("DB_USER", "kongmei"),
		DBPassword:           getEnv("DB_PASSWORD", ""),
		DBName:               getEnv("DB_NAME", "r18"),
		DBMaxConn:            getEnvInt("DB_MAX_CONN", 20),
		DBMinConn:            getEnvInt("DB_MIN_CONN", 5),
		ServerHost:           getEnv("SERVER_HOST", "0.0.0.0"),
		ServerPort:           getEnv("SERVER_PORT", "18080"),
		SupplementAdminToken: getEnv("SUPPLEMENT_ADMIN_TOKEN", ""),
		RequestSlowLogMs:     getEnvInt("REQUEST_SLOW_LOG_MS", 500),
		EnablePprof:          getEnvBool("ENABLE_PPROF", false),
		CacheTTLSeconds:      getEnvInt("CACHE_TTL_SECONDS", 300),
		CORSAllowOrigins:     getEnvList("CORS_ALLOW_ORIGINS"),
		SourceProxyURL:       firstConfiguredEnv("JAVINFO_SOURCE_PROXY_URL", "SOURCE_PROXY_URL", "HTTP_PROXY", "HTTPS_PROXY"),
		CFSolverURL:          firstConfiguredEnv("JAVINFO_CF_SOLVER_URL", "CF_SOLVER_URL"),
		MagnetsEnabled:       getEnvBool("MAGNETS_ENABLED", true),
		SukebeiBaseURL:       getEnv("SUKEBEI_BASE_URL", "https://sukebei.nyaa.si"),
		JavdbCliBin:          firstConfiguredEnv("JAVDB_CLI_BIN", "JAVDB_CLI"),
		MagnetCacheTTLSeconds: getEnvInt("MAGNET_CACHE_TTL_SECONDS", 600),
		JavbusMagnetsEnabled: getEnvBool("JAVBUS_MAGNETS_ENABLED", true),
		JavbusBaseURL:        getEnv("JAVBUS_BASE_URL", "https://www.javbus.com"),
		JavbusCookieFile:     getEnv("JAVBUS_COOKIE_FILE", "data/javbus_dv_cookie.txt"),
		JavbusQuizFile:       getEnv("JAVBUS_QUIZ_FILE", ""),
		JavbusDVCookie:       getEnv("JAVBUS_DV_COOKIE", ""),
	}
}

func firstConfiguredEnv(keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			return value
		}
	}
	return ""
}

func (cfg Config) Validate() error {
	if !cfg.IsProduction() {
		return nil
	}
	if cfg.EnablePprof && strings.TrimSpace(cfg.SupplementAdminToken) == "" {
		return errors.New("SUPPLEMENT_ADMIN_TOKEN is required when ENABLE_PPROF=true and APP_ENV=production")
	}
	if strings.TrimSpace(cfg.SupplementAdminToken) == "" {
		return errors.New("SUPPLEMENT_ADMIN_TOKEN is required when APP_ENV=production")
	}
	return nil
}

func (cfg Config) IsProduction() bool {
	return strings.EqualFold(strings.TrimSpace(cfg.AppEnv), "production")
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func getEnvInt(key string, defaultValue int32) int32 {
	if value := os.Getenv(key); value != "" {
		if i, err := strconv.ParseInt(value, 10, 32); err == nil {
			return int32(i)
		}
	}
	return defaultValue
}

func getEnvBool(key string, defaultValue bool) bool {
	if value := os.Getenv(key); value != "" {
		if b, err := strconv.ParseBool(value); err == nil {
			return b
		}
	}
	return defaultValue
}

func getEnvList(key string) []string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	items := make([]string, 0, len(parts))
	for _, part := range parts {
		item := strings.TrimSpace(part)
		if item != "" {
			items = append(items, item)
		}
	}
	return items
}
