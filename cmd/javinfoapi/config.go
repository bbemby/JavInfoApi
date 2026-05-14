package main

import (
	"os"
	"strconv"
)

// Config holds all configuration.
type Config struct {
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
}

func loadConfig() Config {
	return Config{
		DBHost:               getEnv("DB_HOST", "localhost"),
		DBPort:               getEnv("DB_PORT", "5432"),
		DBUser:               getEnv("DB_USER", "kongmei"),
		DBPassword:           getEnv("DB_PASSWORD", ""),
		DBName:               getEnv("DB_NAME", "r18"),
		DBMaxConn:            getEnvInt("DB_MAX_CONN", 20),
		DBMinConn:            getEnvInt("DB_MIN_CONN", 5),
		ServerHost:           getEnv("SERVER_HOST", "0.0.0.0"),
		ServerPort:           getEnv("SERVER_PORT", "8080"),
		SupplementAdminToken: getEnv("SUPPLEMENT_ADMIN_TOKEN", ""),
		RequestSlowLogMs:     getEnvInt("REQUEST_SLOW_LOG_MS", 500),
		EnablePprof:          getEnvBool("ENABLE_PPROF", false),
		CacheTTLSeconds:      getEnvInt("CACHE_TTL_SECONDS", 300),
	}
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func getEnvInt(key string, defaultValue int32) int32 {
	if value := os.Getenv(key); value != "" {
		if i, err := strconv.Atoi(value); err == nil {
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
