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
	return parse(os.Args[1:], flag.ExitOnError)
}

func parse(args []string, errorHandling flag.ErrorHandling) Config {
	var cfg Config
	flags := flag.NewFlagSet("gophermart", errorHandling)
	flags.StringVar(&cfg.Address, "a", ":8080", "HTTP server address")
	flags.StringVar(&cfg.DatabaseURI, "d", "", "PostgreSQL connection URI")
	flags.StringVar(&cfg.AccrualAddress, "r", "", "Accrual service address")
	_ = flags.Parse(args)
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
