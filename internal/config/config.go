// Package config loads the server, database and accrual settings.
package config

import (
	"flag"
	"os"
)

// Config contains the application's startup settings.
type Config struct {
	Address        string
	DatabaseURI    string
	AccrualAddress string
}

// Load parses flags and applies environment variables with higher priority.
func Load() Config {
	var cfg Config
	flag.StringVar(&cfg.Address, "a", ":8080", "HTTP server address")
	flag.StringVar(&cfg.DatabaseURI, "d", "", "PostgreSQL connection URI")
	flag.StringVar(&cfg.AccrualAddress, "r", "", "Accrual service address")
	flag.Parse()
	if value := os.Getenv("RUN_ADDRESS"); value != "" {
		cfg.Address = value
	}
	if value := os.Getenv("DATABASE_URI"); value != "" {
		cfg.DatabaseURI = value
	}
	if value := os.Getenv("ACCRUAL_SYSTEM_ADDRESS"); value != "" {
		cfg.AccrualAddress = value
	}
	return cfg
}
