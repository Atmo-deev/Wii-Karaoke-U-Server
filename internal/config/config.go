// Copyright (c) 2026 Atmo
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"fmt"
	"os"
	"strconv"

	"github.com/joho/godotenv"
)

// Config holds all runtime configuration loaded from environment variables.
type Config struct {
	NEXAccessKey        string
	NEXAuthAddr         string
	NEXSecureAddr       string
	NEXSecurePublicHost string
	NEXSecurePublicPort int
	NEXKerberosPassword string

	PretendoAccountURL string

	CDNAddr      string
	CDNHTTPSAddr string
	CDNBaseURL   string
	AssetsDir    string

	DatabaseURL string
}

// Load reads optional .env files and populates Config from environment variables.
func Load() (*Config, error) {
	_ = godotenv.Load()

	portStr := getEnv("NEX_SECURE_PUBLIC_PORT", "60001")
	securePort, err := strconv.Atoi(portStr)
	if err != nil {
		return nil, fmt.Errorf("invalid NEX_SECURE_PUBLIC_PORT %q: %w", portStr, err)
	}

	cfg := &Config{
		NEXAccessKey:        getEnv("NEX_ACCESS_KEY", "00000000"),
		NEXAuthAddr:         getEnv("NEX_AUTH_ADDR", "0.0.0.0:60000"),
		NEXSecureAddr:       getEnv("NEX_SECURE_ADDR", "0.0.0.0:60001"),
		NEXSecurePublicHost: getEnv("NEX_SECURE_PUBLIC_HOST", "127.0.0.1"),
		NEXSecurePublicPort: securePort,
		NEXKerberosPassword: getEnv("NEX_KERBEROS_PASSWORD", "wii-karaoke-u-dev-secret"),
		PretendoAccountURL:  getEnv("PRETENDO_ACCOUNT_URL", "https://account.pretendo.cc"),
		CDNAddr:             getEnv("CDN_ADDR", "0.0.0.0:8080"),
		CDNHTTPSAddr:        getEnv("CDN_HTTPS_ADDR", "0.0.0.0:443"),
		CDNBaseURL:          getEnv("CDN_BASE_URL", "http://127.0.0.1:8080"),
		AssetsDir:           getEnv("ASSETS_DIR", "./assets"),
		DatabaseURL:         getEnv("DATABASE_URL", "postgres://postgres:postgres@localhost:5432/wiikaraoke?sslmode=disable"),
	}

	return cfg, nil
}

func getEnv(key, fallback string) string {
	if val, ok := os.LookupEnv(key); ok && val != "" {
		return val
	}
	return fallback
}
