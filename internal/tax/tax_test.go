package tax

import (
	"math"
	"testing"
)

func TestAdditionalSchoolTax2026And2027(t *testing.T) {
	b2026 := Brackets{ThresholdLow: 3_000_000, ThresholdHigh: 4_000_000, RateLow: 0.002, RateHigh: 0.004}
	b2027 := Brackets{ThresholdLow: 3_000_000, ThresholdHigh: 4_000_000, RateLow: 0.003, RateHigh: 0.006}

	if got := AdditionalSchoolTax(2_999_999, b2026); got != 0 {
		t.Fatalf("below threshold: got %v", got)
	}
	if got := AdditionalSchoolTax(3_500_000, b2026); math.Abs(got-1000) > 1e-9 {
		t.Fatalf("2026 mid bracket: got %v want 1000", got)
	}
	if got := AdditionalSchoolTax(5_000_000, b2026); math.Abs(got-6000) > 1e-9 {
		t.Fatalf("2026 high bracket: got %v want 6000", got)
	}
	if got := AdditionalSchoolTax(3_500_000, b2027); math.Abs(got-1500) > 1e-9 {
		t.Fatalf("2027 mid bracket: got %v want 1500", got)
	}
	if got := AdditionalSchoolTax(5_000_000, b2027); math.Abs(got-9000) > 1e-9 {
		t.Fatalf("2027 high bracket: got %v want 9000", got)
	}
}

func TestYear1SavingsMarginalBrackets(t *testing.T) {
	mill := 3.36394
	b2026 := Brackets{ThresholdLow: 3_000_000, ThresholdHigh: 4_000_000, RateLow: 0.002, RateHigh: 0.004}
	b2027 := Brackets{ThresholdLow: 3_000_000, ThresholdHigh: 4_000_000, RateLow: 0.003, RateHigh: 0.006}

	// Reduce a $5.0M Class 1 assessment to $4.5M.
	save2026 := Year1Savings(5_000_000, 4_500_000, mill, true, b2026)
	want2026 := PropertyTax(5_000_000, mill, true, b2026) - PropertyTax(4_500_000, mill, true, b2026)
	if math.Abs(save2026-want2026) > 1e-9 {
		t.Fatalf("2026 savings %v want %v", save2026, want2026)
	}
	// 0.4% on the $500k slice above $4M plus mill rate on $500k.
	want2026Exact := 500_000*mill/1000 + 500_000*0.004
	if math.Abs(save2026-want2026Exact) > 1e-6 {
		t.Fatalf("2026 savings %v want %v", save2026, want2026Exact)
	}

	save2027 := Year1Savings(5_000_000, 4_500_000, mill, true, b2027)
	want2027Exact := 500_000*mill/1000 + 500_000*0.006
	if math.Abs(save2027-want2027Exact) > 1e-6 {
		t.Fatalf("2027 savings %v want %v", save2027, want2027Exact)
	}

	// Crossing the $3M-$4M bracket: $3.6M -> $3.2M uses the lower marginal rate.
	save2026Low := Year1Savings(3_600_000, 3_200_000, mill, true, b2026)
	want2026Low := 400_000*mill/1000 + 400_000*0.002
	if math.Abs(save2026Low-want2026Low) > 1e-6 {
		t.Fatalf("2026 low-bracket savings %v want %v", save2026Low, want2026Low)
	}
	save2027Low := Year1Savings(3_600_000, 3_200_000, mill, true, b2027)
	want2027Low := 400_000*mill/1000 + 400_000*0.003
	if math.Abs(save2027Low-want2027Low) > 1e-6 {
		t.Fatalf("2027 low-bracket savings %v want %v", save2027Low, want2027Low)
	}

	// Class 6 has no Additional School Tax.
	saveC6 := Year1Savings(5_000_000, 4_500_000, 12.46720, false, b2027)
	wantC6 := 500_000 * 12.46720 / 1000
	if math.Abs(saveC6-wantC6) > 1e-6 {
		t.Fatalf("class 6 savings %v want %v", saveC6, wantC6)
	}
}
