package scheduler

import (
	"errors"
	"testing"
	"time"
)

func TestConfigValidate(t *testing.T) {
	valid := Config{MaximumBatch: 16, MaximumCache: 128, LookAhead: time.Minute, ReconcileInterval: 100 * time.Millisecond, DatabaseTimeout: 2 * time.Second, LeaseDuration: 30 * time.Second, RenewInterval: 5 * time.Second}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	large := valid
	large.MaximumBatch, large.MaximumCache, large.LookAhead = 100_000, 1_000_000, 7*24*time.Hour
	if err := large.Validate(); err != nil {
		t.Fatalf("library set an upper limit: %v", err)
	}
	for name, change := range map[string]func(*Config){
		"batch":      func(config *Config) { config.MaximumBatch = 0 },
		"cache":      func(config *Config) { config.MaximumCache = 0 },
		"look ahead": func(config *Config) { config.LookAhead = 0 },
		"reconcile":  func(config *Config) { config.ReconcileInterval = 0 },
		"renew":      func(config *Config) { config.RenewInterval = config.LeaseDuration/3 + 1 },
		"timeout":    func(config *Config) { config.DatabaseTimeout = config.LeaseDuration },
		"no timeout": func(config *Config) { config.DatabaseTimeout = 0 },
		"no lease":   func(config *Config) { config.LeaseDuration = 0 },
	} {
		config := valid
		change(&config)
		if err := config.Validate(); !errors.Is(err, ErrConfiguration) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := NewSlots(0); !errors.Is(err, ErrConfiguration) {
		t.Fatal(err)
	}
}
