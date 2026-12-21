package config

import (
	"flag"
	"os"
	"testing"
)

func TestLoad(t *testing.T) {
	oldFlags, oldArgs := flag.CommandLine, os.Args
	t.Cleanup(func() {
		flag.CommandLine, os.Args = oldFlags, oldArgs
	})
	for _, key := range []string{"RUN_ADDRESS", "DATABASE_URI", "ACCRUAL_SYSTEM_ADDRESS"} {
		t.Setenv(key, "")
	}

	flag.CommandLine = flag.NewFlagSet("gophermart", flag.ContinueOnError)
	os.Args = []string{"gophermart", "-a", ":8081", "-d", "postgres://flag", "-r", "http://flag"}
	cfg := Load()
	if cfg.Address != ":8081" || cfg.DatabaseURI != "postgres://flag" || cfg.AccrualAddress != "http://flag" {
		t.Fatalf("flags were not applied: %+v", cfg)
	}

	t.Setenv("RUN_ADDRESS", ":8082")
	t.Setenv("DATABASE_URI", "postgres://env")
	t.Setenv("ACCRUAL_SYSTEM_ADDRESS", "http://env")
	flag.CommandLine = flag.NewFlagSet("gophermart", flag.ContinueOnError)
	cfg = Load()
	if cfg.Address != ":8082" || cfg.DatabaseURI != "postgres://env" || cfg.AccrualAddress != "http://env" {
		t.Fatalf("environment did not override flags: %+v", cfg)
	}
}
