package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDotEnvDoesNotOverrideRealEnv(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("REPORT_YEAR=2025\nTAX_YEAR=2026\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}

	t.Setenv("REPORT_YEAR", "2026")
	t.Setenv("DRY_RUN", "true")
	cfg, err := Load(Args{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ReportYear != 2026 {
		t.Fatalf("real env should override .env, got %d", cfg.ReportYear)
	}
	if cfg.TaxYear != 2026 {
		t.Fatalf("expected TAX_YEAR from .env, got %d", cfg.TaxYear)
	}
}

func TestValidateRequiresSheetsConfig(t *testing.T) {
	cfg := &Config{ReportYear: 2026, DryRun: false}
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected missing config error")
	}
	cfg.DryRun = true
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}
