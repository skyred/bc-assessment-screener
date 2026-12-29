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

func TestLoadFilterAndHistoryDefaults(t *testing.T) {
	t.Setenv("DRY_RUN", "true")
	t.Setenv("REPORT_YEAR", "2026")
	cfg, err := Load(Args{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MinEstSavings != 500 {
		t.Fatalf("MIN_EST_SAVINGS default %v", cfg.MinEstSavings)
	}
	if cfg.MinAssessedValue != 50_000 {
		t.Fatalf("MIN_ASSESSED_VALUE default %v", cfg.MinAssessedValue)
	}
	if cfg.NewConstructionFilter != "exclude" {
		t.Fatalf("new construction default %q", cfg.NewConstructionFilter)
	}
	if !cfg.EnableHistory {
		t.Fatal("history should be enabled by default")
	}
	if cfg.PlacesLimit != 500 {
		t.Fatalf("PLACES_LIMIT default %d", cfg.PlacesLimit)
	}
	if cfg.GooglePlacesAPIKey != "" {
		t.Fatalf("places key should default empty, got %q", cfg.GooglePlacesAPIKey)
	}
	if !cfg.EnableOSM {
		t.Fatal("OSM enrichment should be enabled by default")
	}
	if cfg.OSMLimit != 50 {
		t.Fatalf("OSM_LIMIT default %d", cfg.OSMLimit)
	}

	cfg, err = Load(Args{DryRun: true, NoHistory: true})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.EnableHistory {
		t.Fatal("--no-history should disable history")
	}

	cfg, err = Load(Args{DryRun: true, NoOSM: true})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.EnableOSM {
		t.Fatal("--no-osm should disable OSM enrichment")
	}

	zero := 0.0
	cfg, err = Load(Args{DryRun: true, MinEstSavings: &zero, MinAssessedValue: &zero})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MinEstSavings != 0 || cfg.MinAssessedValue != 0 {
		t.Fatalf("cli floors should override defaults: %+v", cfg)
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
