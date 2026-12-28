package pipeline

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/skyred/bc-assessment-screener/internal/config"
)

func TestDryRunSampleCSV(t *testing.T) {
	cfg := &config.Config{
		ReportYear:               2026,
		TaxYear:                  2027,
		CSVPath:                  filepath.Join("..", "..", "testdata", "property-tax-report-sample.csv"),
		DryRun:                   true,
		BatchSize:                300,
		YoYExcessThresholdPct:    5,
		EquityGapThresholdPct:    25,
		MinPeerGroupSize:         3,
		HighValueClass1Threshold: 4_000_000,
		MillRateClass1:           3.36394,
		MillRateClass5:           12.36672,
		MillRateClass6:           12.46720,
		ASTThresholdLow:          3_000_000,
		ASTThresholdHigh:         4_000_000,
		ASTRateLow:               0.003,
		ASTRateHigh:              0.006,
		InferASTRateLow:          0.002,
		InferASTRateHigh:         0.004,
		LandUtilityAllowance:     12_000,
		StrataUtilityAllowance:   4_000,
		ClassMatchRelTol:         0.03,
		ClassMatchAbsTol:         75,
	}
	var buf bytes.Buffer
	res, err := Run(cfg, Options{Out: &buf})
	if err != nil {
		t.Fatal(err)
	}
	if res.Summary.Properties != 12 {
		t.Fatalf("properties %d", res.Summary.Properties)
	}
	out := buf.String()
	if !strings.Contains(out, "inferred_class distribution:") {
		t.Fatalf("missing summary: %s", out)
	}
	if res.Summary.ClassCounts["Class 1 (Residential)"] == 0 {
		t.Fatalf("expected class 1 rows: %+v", res.Summary.ClassCounts)
	}
	if res.Summary.ClassCounts["Unknown"] == 0 {
		t.Fatalf("expected unknown/zero row: %+v", res.Summary.ClassCounts)
	}
	if !strings.Contains(out, "excluded new_construction:") {
		t.Fatalf("missing filter summary: %s", out)
	}
}

func TestDryRunHistoryAndExportCSV(t *testing.T) {
	exportPath := filepath.Join(t.TempDir(), "flagged.csv")
	cfg := &config.Config{
		ReportYear:               2026,
		TaxYear:                  2027,
		CSVPath:                  filepath.Join("..", "..", "testdata", "property-tax-report-sample.csv"),
		DryRun:                   true,
		EnableHistory:            true,
		HistoryCSVPrev2:          filepath.Join("..", "..", "testdata", "property-tax-report-2024-sample.csv"),
		HistoryCSVPrev1:          filepath.Join("..", "..", "testdata", "property-tax-report-2025-sample.csv"),
		ExportCSV:                exportPath,
		BatchSize:                300,
		YoYExcessThresholdPct:    5,
		EquityGapThresholdPct:    25,
		MinPeerGroupSize:         3,
		HighValueClass1Threshold: 4_000_000,
		MillRateClass1:           3.36394,
		MillRateClass5:           12.36672,
		MillRateClass6:           12.46720,
		ASTThresholdLow:          3_000_000,
		ASTThresholdHigh:         4_000_000,
		ASTRateLow:               0.003,
		ASTRateHigh:              0.006,
		InferASTRateLow:          0.002,
		InferASTRateHigh:         0.004,
		LandUtilityAllowance:     12_000,
		StrataUtilityAllowance:   4_000,
		ClassMatchRelTol:         0.03,
		ClassMatchAbsTol:         75,
		NewConstructionFilter:    "off",
	}
	var buf bytes.Buffer
	res, err := Run(cfg, Options{Out: &buf})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "exported") {
		t.Fatalf("missing export log: %s", buf.String())
	}
	if res.Summary.HistoryMatched2024 == 0 && res.Summary.HistoryMatched2025 == 0 {
		t.Fatalf("expected history matches, summary=%+v flagged=%+v", res.Summary, res.Flagged)
	}
	var matched bool
	for _, row := range res.Flagged {
		if row.PID == "YOY-OUT" {
			matched = row.HasVal2024 && row.Val2024 == 960_000 && row.HasVal2025 && row.Val2025 == 1_000_000 && row.Val2026 == 1_500_000 && row.HasChange3Yr
		}
	}
	if !matched {
		t.Fatalf("YOY-OUT history not joined: %+v", res.Flagged)
	}
	if _, err := filepath.Abs(exportPath); err != nil {
		t.Fatal(err)
	}
}
