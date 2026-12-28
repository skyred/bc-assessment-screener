package screen

import (
	"testing"

	"github.com/skyred/bc-assessment-screener/internal/classify"
	"github.com/skyred/bc-assessment-screener/internal/opendata"
	"github.com/skyred/bc-assessment-screener/internal/tax"
)

func TestMedian(t *testing.T) {
	if got := Median([]float64{3, 1, 2}); got != 2 {
		t.Fatalf("odd median %v", got)
	}
	if got := Median([]float64{4, 1, 3, 2}); got != 2.5 {
		t.Fatalf("even median %v", got)
	}
}

func TestYoYPeerMedianAndOutlierFlag(t *testing.T) {
	props := []opendata.Property{
		commercial("P1", "F1", "010", 1_000_000, 1_000_000, 12_467.20),
		commercial("P2", "F2", "010", 1_000_000, 1_010_000, 12_467.20),
		commercial("P3", "F3", "010", 1_000_000, 1_005_000, 12_467.20),
		commercial("OUT", "FOUT", "010", 1_500_000, 1_000_000, 18_700.80),
	}
	params := testScreenParams()
	params.MinPeerGroupSize = 3
	params.YoYExcessThresholdPct = 5

	flagged, summary := Screen(props, nil, params)
	if summary.ClassCounts[classify.Class6] != 4 {
		t.Fatalf("expected 4 class 6, got %+v", summary.ClassCounts)
	}

	var outlier *Row
	for i := range flagged {
		if flagged[i].PID == "OUT" {
			outlier = &flagged[i]
		}
		if flagged[i].PID != "OUT" && flagged[i].YoYExcessPct >= 5 {
			t.Fatalf("peer %s should not be a YoY outlier: excess %.2f", flagged[i].PID, flagged[i].YoYExcessPct)
		}
	}
	if outlier == nil {
		t.Fatalf("expected outlier to be flagged, flagged=%+v", flagged)
	}
	if outlier.PeerMedianYoYPct > -0.2 || outlier.PeerMedianYoYPct < -1.1 {
		// peers: 0, -0.990, -0.497, +50; median of 4 values is average of -0.497 and 0 = -0.2487
		t.Fatalf("peer median yoy %.4f", outlier.PeerMedianYoYPct)
	}
	if outlier.YoYPct < 49 || outlier.YoYExcessPct < 5 {
		t.Fatalf("outlier yoy=%.2f excess=%.2f", outlier.YoYPct, outlier.YoYExcessPct)
	}
	if outlier.EstYear1TaxSavings <= 0 {
		t.Fatalf("expected positive year-1 savings")
	}
}

func commercial(pid, folio, neigh string, current, previous, levy float64) opendata.Property {
	return opendata.Property{
		PID:                      pid,
		Folio:                    folio,
		LegalType:                "STRATA",
		ZoningClassification:     "Commercial",
		ZoningDistrict:           "C-2",
		NeighbourhoodCode:        neigh,
		CurrentLandValue:         current / 2,
		CurrentImprovementValue:  current / 2,
		PreviousLandValue:        previous / 2,
		PreviousImprovementValue: previous / 2,
		TaxLevy:                  levy,
		StreetName:               "TEST ST",
	}
}

func testScreenParams() Params {
	return Params{
		Classify: classify.Params{
			MillRateClass1:         3.36394,
			MillRateClass5:         12.36672,
			MillRateClass6:         12.46720,
			AST:                    tax.Brackets{ThresholdLow: 3_000_000, ThresholdHigh: 4_000_000, RateLow: 0.002, RateHigh: 0.004},
			LandUtilityAllowance:   12_000,
			StrataUtilityAllowance: 4_000,
			RelTol:                 0.03,
			AbsTol:                 75,
		},
		SavingsMillClass1:        3.36394,
		SavingsMillClass5:        12.36672,
		SavingsMillClass6:        12.46720,
		SavingsAST:               tax.Brackets{ThresholdLow: 3_000_000, ThresholdHigh: 4_000_000, RateLow: 0.003, RateHigh: 0.006},
		YoYExcessThresholdPct:    5,
		EquityGapThresholdPct:    25,
		MinPeerGroupSize:         3,
		HighValueClass1Threshold: 4_000_000,
		Filters: FilterParams{
			NewConstructionMode: NewConstructionOff,
		},
	}
}
