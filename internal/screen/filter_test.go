package screen

import (
	"strings"
	"testing"

	"github.com/skyred/bc-assessment-screener/internal/classify"
	"github.com/skyred/bc-assessment-screener/internal/opendata"
	"github.com/skyred/bc-assessment-screener/internal/tax"
)

func defaultFilterParams() FilterParams {
	return FilterParams{
		NewConstructionMode:         NewConstructionExclude,
		NewConstructionImpRatio:     2.0,
		NewConstructionBlankYBRatio: 1.5,
		NewConstructionLowPrevImp:   100_000,
		NewConstructionImpShare:     0.60,
		NewConstructionRecentYears:  3,
		ReportYear:                  2026,
	}
}

func TestIsNewConstructionNamedPatterns(t *testing.T) {
	p := defaultFilterParams()
	cases := []struct {
		name string
		prop opendata.Property
		want bool
	}{
		{
			name: "8491 Cambie new construction",
			prop: opendata.Property{
				CurrentLandValue: 17_140_000, CurrentImprovementValue: 127_918_000,
				PreviousLandValue: 26_119_000, PreviousImprovementValue: 22_756_000,
			},
			want: true,
		},
		{
			name: "5780 Alberta new construction",
			prop: opendata.Property{
				CurrentLandValue: 14_448_000, CurrentImprovementValue: 111_250_000,
				PreviousLandValue: 22_017_000, PreviousImprovementValue: 24_887_000,
			},
			want: true,
		},
		{
			name: "8420 Ash new construction",
			prop: opendata.Property{
				CurrentLandValue: 21_779_000, CurrentImprovementValue: 112_260_000,
				PreviousLandValue: 33_188_000, PreviousImprovementValue: 20_893_000,
			},
			want: true,
		},
		{
			name: "277 42nd Ave W new construction",
			prop: opendata.Property{
				CurrentLandValue: 13_573_000, CurrentImprovementValue: 64_823_000,
				PreviousLandValue: 20_683_000, PreviousImprovementValue: 4_839_000,
			},
			want: true,
		},
		{
			name: "3619 Arbutus late-stage blank year_built",
			prop: opendata.Property{
				CurrentLandValue: 9_196_000, CurrentImprovementValue: 71_360_000,
				PreviousLandValue: 14_013_000, PreviousImprovementValue: 39_421_000,
			},
			want: true,
		},
		{
			name: "land-driven established jump",
			prop: opendata.Property{
				YearBuilt:                "1969",
				CurrentLandValue:         28_541_000,
				CurrentImprovementValue:  227_000,
				PreviousLandValue:        14_896_000,
				PreviousImprovementValue: 220_000,
			},
			want: false,
		},
		{
			name: "normal improvement jump established",
			prop: opendata.Property{
				YearBuilt:                "1977",
				CurrentLandValue:         3_395_000,
				CurrentImprovementValue:  729_000,
				PreviousLandValue:        2_846_000,
				PreviousImprovementValue: 528_000,
			},
			want: false,
		},
		{
			name: "low-base rebuild with stale year_built",
			prop: opendata.Property{
				YearBuilt:                "1932",
				CurrentLandValue:         2_932_000,
				CurrentImprovementValue:  3_125_000,
				PreviousLandValue:        3_198_000,
				PreviousImprovementValue: 10_000,
			},
			want: true,
		},
		{
			name: "established large improvement jump kept",
			prop: opendata.Property{
				YearBuilt:                "1949",
				CurrentLandValue:         2_613_000,
				CurrentImprovementValue:  9_307_000,
				PreviousLandValue:        3_499_000,
				PreviousImprovementValue: 1_316_000,
			},
			want: false,
		},
	}
	for _, tc := range cases {
		if got := IsNewConstruction(tc.prop, p); got != tc.want {
			t.Fatalf("%s: got %t want %t", tc.name, got, tc.want)
		}
	}
}

func TestScreenExcludesNewConstructionAndFloors(t *testing.T) {
	peers := []opendata.Property{
		class1High("P1", "F1", "010", 5_000_000, 1_000_000, 4_900_000, 980_000, "1990"),
		class1High("P2", "F2", "010", 5_000_000, 1_000_000, 4_950_000, 990_000, "1991"),
		class1High("P3", "F3", "010", 5_000_000, 1_000_000, 4_920_000, 985_000, "1992"),
	}
	newBuild := class1High("NEW", "FNEW", "010", 17_140_000, 127_918_000, 26_119_000, 22_756_000, "")
	landJump := class1High("LAND", "FLAND", "010", 28_541_000, 227_000, 14_896_000, 220_000, "1969")
	lowValue := commercial("LOW", "FLOW", "010", 40_000, 20_000, 498.69)
	tinySavings := commercial("TINY", "FTINY", "010", 80_000, 75_000, 997.38)

	props := append([]opendata.Property{}, peers...)
	props = append(props, newBuild, landJump, lowValue, tinySavings)

	params := testScreenParams()
	params.HighValueClass1Threshold = 4_000_000
	params.Filters = defaultFilterParams()
	params.Filters.MinAssessedValue = 50_000
	params.Filters.MinEstSavings = 500

	flagged, summary := Screen(props, nil, params)
	if summary.FlaggedBeforeFilters == 0 {
		t.Fatalf("expected some pre-filter flags, summary=%+v flagged=%+v", summary, flagged)
	}
	if summary.ExcludedNewConstruction < 1 {
		t.Fatalf("expected new construction exclusion, summary=%+v", summary)
	}
	if summary.ExcludedMinAssessedValue < 1 {
		t.Fatalf("expected min assessed exclusion, summary=%+v", summary)
	}

	for _, row := range flagged {
		if row.PID == "NEW" {
			t.Fatalf("new construction row should be excluded")
		}
		if row.PID == "LOW" {
			t.Fatalf("low assessed row should be excluded")
		}
		if row.CurrentTotalValue < 50_000 {
			t.Fatalf("row below min assessed survived: %+v", row)
		}
		if row.EstYear1TaxSavings < 500 {
			t.Fatalf("row below min savings survived: %+v", row)
		}
	}

	var keptLand bool
	for _, row := range flagged {
		if row.PID == "LAND" {
			keptLand = true
		}
	}
	if !keptLand {
		t.Fatalf("land-driven established jump should remain flagged, flagged=%+v", flagged)
	}
}

func TestScreenMinEstSavingsFloor(t *testing.T) {
	props := []opendata.Property{
		commercial("P1", "F1", "010", 1_000_000, 1_000_000, 12_467.20),
		commercial("P2", "F2", "010", 1_000_000, 1_010_000, 12_467.20),
		commercial("P3", "F3", "010", 1_000_000, 1_005_000, 12_467.20),
		commercial("OUT", "FOUT", "010", 1_500_000, 1_000_000, 18_700.80),
		commercial("SMALL", "FSMALL", "011", 90_000, 80_000, 1_122.05),
		commercial("S1", "FS1", "011", 90_000, 90_000, 1_122.05),
		commercial("S2", "FS2", "011", 90_000, 90_100, 1_122.05),
		commercial("S3", "FS3", "011", 90_000, 89_900, 1_122.05),
	}
	params := testScreenParams()
	params.Filters = FilterParams{NewConstructionMode: NewConstructionOff, MinEstSavings: 500}
	flagged, summary := Screen(props, nil, params)
	if summary.ExcludedMinEstSavings < 1 {
		t.Fatalf("expected min savings exclusion, summary=%+v flagged=%+v", summary, flagged)
	}
	for _, row := range flagged {
		if row.PID == "SMALL" {
			t.Fatalf("tiny savings row should be excluded")
		}
		if row.EstYear1TaxSavings < 500 {
			t.Fatalf("savings floor missed %+v", row)
		}
	}
	var kept bool
	for _, row := range flagged {
		if row.PID == "OUT" {
			kept = true
		}
	}
	if !kept {
		t.Fatalf("large outlier should remain, flagged=%+v", flagged)
	}
}

func TestScreenTagsNewConstructionWhenConfigured(t *testing.T) {
	props := []opendata.Property{
		class1High("P1", "F1", "010", 5_000_000, 1_000_000, 4_900_000, 980_000, "1990"),
		class1High("P2", "F2", "010", 5_000_000, 1_000_000, 4_950_000, 990_000, "1991"),
		class1High("P3", "F3", "010", 5_000_000, 1_000_000, 4_920_000, 985_000, "1992"),
		class1High("NEW", "FNEW", "010", 17_140_000, 127_918_000, 26_119_000, 22_756_000, ""),
	}
	params := testScreenParams()
	params.Filters = defaultFilterParams()
	params.Filters.NewConstructionMode = NewConstructionTag
	flagged, summary := Screen(props, nil, params)
	if summary.ExcludedNewConstruction != 0 {
		t.Fatalf("tag mode should not exclude, summary=%+v", summary)
	}
	var tagged bool
	for _, row := range flagged {
		if row.PID == "NEW" {
			tagged = strings.Contains(row.FlagReasons, "new_construction")
		}
	}
	if !tagged {
		t.Fatalf("expected tagged new construction row, flagged=%+v", flagged)
	}
}

func TestHistoryHeaderColumns(t *testing.T) {
	h := Header(false, true, 2026)
	want := []string{"val_2024", "val_2025", "val_2026", "3yr_change_pct", "imp_2024", "imp_2025", "tax_2024", "tax_2025"}
	joined := strings.Join(h, ",")
	for _, col := range want {
		if !strings.Contains(joined, col) {
			t.Fatalf("missing history column %s in %v", col, h)
		}
	}
	row := Row{Val2026: 100, HasVal2024: true, Val2024: 80, HasChange3Yr: true, Change3YrPct: 25}
	vals := row.Values(false, true)
	if len(vals) != len(h) {
		t.Fatalf("values %d header %d", len(vals), len(h))
	}
}

func class1High(pid, folio, neigh string, land, imp, prevLand, prevImp float64, yearBuilt string) opendata.Property {
	total := land + imp
	levy := tax.PropertyTax(total, 3.36394, true, tax.Brackets{ThresholdLow: 3_000_000, ThresholdHigh: 4_000_000, RateLow: 0.002, RateHigh: 0.004})
	return opendata.Property{
		PID:                      pid,
		Folio:                    folio,
		LegalType:                "LAND",
		ZoningClassification:     "Residential Inclusive",
		ZoningDistrict:           "R1-1",
		NeighbourhoodCode:        neigh,
		CurrentLandValue:         land,
		CurrentImprovementValue:  imp,
		PreviousLandValue:        prevLand,
		PreviousImprovementValue: prevImp,
		TaxLevy:                  levy,
		YearBuilt:                yearBuilt,
		StreetName:               "TEST ST",
	}
}

func TestClass1HighHelperInfersClass1(t *testing.T) {
	p := class1High("X", "FX", "010", 5_000_000, 1_000_000, 4_900_000, 980_000, "1990")
	got := classify.Infer(classify.Input{Assessed: p.CurrentTotal(), TaxLevy: p.TaxLevy, ZoningClassification: p.ZoningClassification, LegalType: p.LegalType}, testScreenParams().Classify)
	if got.Class != classify.Class1 {
		t.Fatalf("helper class %s mill %.5f levy %.2f", got.Class, got.EffectiveMillRate, p.TaxLevy)
	}
}
