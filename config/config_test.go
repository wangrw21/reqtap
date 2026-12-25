package config

import (
	"path/filepath"
	"testing"
)

func TestBodyLimitSettingsPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "settings.json")

	got, err := readBodyLimit(path)
	if err != nil {
		t.Fatalf("read missing settings: %v", err)
	}
	if got != DefaultBodyLimitMB {
		t.Fatalf("default body limit = %d, want %d", got, DefaultBodyLimitMB)
	}

	if err := writeBodyLimit(path, 32); err != nil {
		t.Fatalf("write body limit: %v", err)
	}
	got, err = readBodyLimit(path)
	if err != nil {
		t.Fatalf("read saved settings: %v", err)
	}
	if got != 32 {
		t.Fatalf("saved body limit = %d, want 32", got)
	}
}

func TestValidateBodyLimit(t *testing.T) {
	for _, value := range []int64{MinBodyLimitMB, MaxBodyLimitMB} {
		if err := validateBodyLimit(value); err != nil {
			t.Errorf("validateBodyLimit(%d): %v", value, err)
		}
	}
	for _, value := range []int64{0, MinBodyLimitMB - 1, MaxBodyLimitMB + 1} {
		if err := validateBodyLimit(value); err == nil {
			t.Errorf("validateBodyLimit(%d) succeeded, want error", value)
		}
	}
}
