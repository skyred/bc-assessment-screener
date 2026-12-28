package classify

import (
	"math"
	"testing"

	"github.com/skyred/bc-assessment-screener/internal/tax"
)

func testParams() Params {
	return Params{
		MillRateClass1:         3.36394,
		MillRateClass5:         12.36672,
		MillRateClass6:         12.46720,
		AST:                    tax.Brackets{ThresholdLow: 3_000_000, ThresholdHigh: 4_000_000, RateLow: 0.002, RateHigh: 0.004},
		LandUtilityAllowance:   12_000,
		StrataUtilityAllowance: 4_000,
		RelTol:                 0.03,
		AbsTol:                 75,
	}
}

func TestInferClass1Below3M(t *testing.T) {
	assessed := 1_000_000.0
	levy := assessed * 3.36394 / 1000
	got := Infer(Input{Assessed: assessed, TaxLevy: levy, ZoningClassification: "Residential", LegalType: "STRATA"}, testParams())
	if got.Class != Class1 {
		t.Fatalf("got %s want %s (mill %.5f)", got.Class, Class1, got.EffectiveMillRate)
	}
}

func TestInferClass1HighValueWithAST(t *testing.T) {
	p := testParams()
	for _, assessed := range []float64{4_500_000, 8_000_000, 10_000_000} {
		levy := tax.PropertyTax(assessed, p.MillRateClass1, true, p.AST)
		got := Infer(Input{Assessed: assessed, TaxLevy: levy, ZoningClassification: "Residential Inclusive", LegalType: "STRATA"}, p)
		if got.Class != Class1 {
			t.Fatalf("assessed %.0f: got %s want %s mill=%.5f levy=%.2f", assessed, got.Class, Class1, got.EffectiveMillRate, levy)
		}
		naiveMill := levy / assessed * 1000
		if naiveMill <= p.MillRateClass1+0.2 {
			t.Fatalf("expected AST to lift effective mill rate, got %.5f", naiveMill)
		}
	}
}

func TestInferClass1HighValueNotFalseSplit(t *testing.T) {
	p := testParams()
	assessed := 8_000_000.0
	levy := tax.PropertyTax(assessed, p.MillRateClass1, true, p.AST)
	got := Infer(Input{Assessed: assessed, TaxLevy: levy, ZoningClassification: "Residential Inclusive", LegalType: "LAND"}, p)
	if got.Class != Class1 {
		t.Fatalf("high-value Class 1 with AST flagged as %s", got.Class)
	}
	if got.SplitClassAnomaly {
		t.Fatalf("high-value Class 1 should not be a split-class anomaly")
	}
}

func TestInferClass5AndClass6(t *testing.T) {
	p := testParams()
	assessed := 1_000_000.0
	c5 := Infer(Input{Assessed: assessed, TaxLevy: assessed * p.MillRateClass5 / 1000, ZoningClassification: "Industrial", LegalType: "LAND"}, p)
	if c5.Class != Class5 {
		t.Fatalf("class 5: got %s", c5.Class)
	}
	c6 := Infer(Input{Assessed: assessed, TaxLevy: assessed * p.MillRateClass6 / 1000, ZoningClassification: "Commercial", LegalType: "LAND"}, p)
	if c6.Class != Class6 {
		t.Fatalf("class 6: got %s", c6.Class)
	}
	c5u := Infer(Input{Assessed: assessed, TaxLevy: assessed*p.MillRateClass5/1000 + 2500, ZoningClassification: "Industrial", LegalType: "LAND"}, p)
	if c5u.Class != Class5 {
		t.Fatalf("class 5 with utilities: got %s", c5u.Class)
	}
}

func TestInferSplitClassCandidate(t *testing.T) {
	p := testParams()
	assessed := 1_000_000.0
	// Intermediate levy between Class 1 and Class 5/6, beyond utility allowance.
	levy := 8_000.0
	got := Infer(Input{Assessed: assessed, TaxLevy: levy, ZoningClassification: "Commercial", LegalType: "LAND"}, p)
	if got.Class != SplitClass {
		t.Fatalf("got %s want %s mill=%.5f", got.Class, SplitClass, got.EffectiveMillRate)
	}
	if !got.SplitClassAnomaly {
		t.Fatalf("expected split_class_anomaly")
	}
}

func TestInferUnknownAndZero(t *testing.T) {
	p := testParams()
	if got := Infer(Input{Assessed: 0, TaxLevy: 0}, p); got.Class != Unknown {
		t.Fatalf("zero values: got %s", got.Class)
	}
	if got := Infer(Input{Assessed: 1_000_000, TaxLevy: 0}, p); got.Class != Unknown {
		t.Fatalf("zero levy: got %s", got.Class)
	}
	if got := Infer(Input{Assessed: 1_000_000, TaxLevy: 50_000, ZoningClassification: "Residential", LegalType: "STRATA"}, p); got.Class != Unknown {
		t.Fatalf("implausible levy: got %s mill=%.4f", got.Class, got.EffectiveMillRate)
	}
	if math.Abs(Infer(Input{Assessed: 0, TaxLevy: 10}, p).EffectiveMillRate) > 0 {
		t.Fatalf("zero assessed mill rate should be 0")
	}
}

func TestInferRentalWithoutAST(t *testing.T) {
	p := testParams()
	assessed := 6_000_000.0
	levy := assessed * p.MillRateClass1 / 1000 // rental buildings often have no AST
	got := Infer(Input{Assessed: assessed, TaxLevy: levy, ZoningClassification: "Residential Rental", ZoningDistrict: "RR-2B", LegalType: "LAND"}, p)
	if got.Class != Class1 {
		t.Fatalf("rental without AST: got %s", got.Class)
	}
	if !IsTarget(got.Class, "Residential Rental", "RR-2B", assessed, 4_000_000) {
		t.Fatalf("residential rental should be a screening target")
	}
}
