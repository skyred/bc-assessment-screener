package screen

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/skyred/bc-assessment-screener/internal/classify"
	"github.com/skyred/bc-assessment-screener/internal/opendata"
	"github.com/skyred/bc-assessment-screener/internal/tax"
)

type Params struct {
	Classify                 classify.Params
	SavingsMillClass1        float64
	SavingsMillClass5        float64
	SavingsMillClass6        float64
	SavingsAST               tax.Brackets
	YoYExcessThresholdPct    float64
	EquityGapThresholdPct    float64
	MinPeerGroupSize         int
	HighValueClass1Threshold float64
	ParcelJoin               bool
	History                  bool
	Filters                  FilterParams
	RunTimestamp             time.Time
}

type Row struct {
	Key                         string
	InferredClass               string
	EffectiveMillRate           float64
	ZoningClassification        string
	PID                         string
	Folio                       string
	Address                     string
	NeighbourhoodCode           string
	ZoningDistrict              string
	LegalType                   string
	CurrentLandValue            float64
	CurrentImprovementValue     float64
	CurrentTotalValue           float64
	PreviousLandValue           float64
	PreviousImprovementValue    float64
	PreviousTotalValue          float64
	YoYPct                      float64
	PeerMedianYoYPct            float64
	YoYExcessPct                float64
	LotSqFt                     float64
	DollarsPerLotSqFt           float64
	PeerMedianDollarsPerLotSqFt float64
	EquityGapPct                float64
	SplitClassAnomaly           bool
	EstYear1TaxSavings          float64
	FlagReasons                 string
	TaxLevy                     float64
	RunTimestamp                string
	Val2024                     float64
	Val2025                     float64
	Val2026                     float64
	HasVal2024                  bool
	HasVal2025                  bool
	Change3YrPct                float64
	HasChange3Yr                bool
	Imp2024                     float64
	Imp2025                     float64
	HasImp2024                  bool
	HasImp2025                  bool
	Tax2024                     float64
	Tax2025                     float64
	HasTax2024                  bool
	HasTax2025                  bool
	BusinessName                string
	BusinessType                string
	Phone                       string
	Website                     string
	Source                      string
}

type Summary struct {
	Properties               int
	ClassCounts              map[string]int
	TargetCount              int
	FlaggedBeforeFilters     int
	ExcludedNewConstruction  int
	ExcludedMinAssessedValue int
	ExcludedMinEstSavings    int
	FlaggedCount             int
	ParcelJoin               bool
	History                  bool
	HistoryMatched2024       int
	HistoryMatched2025       int
	Sample                   []Row
}

func Screen(props []opendata.Property, parcels opendata.ParcelAreas, p Params) ([]Row, Summary) {
	if p.RunTimestamp.IsZero() {
		p.RunTimestamp = time.Now().UTC()
	}
	ts := p.RunTimestamp.Format(time.RFC3339)

	type scored struct {
		prop   opendata.Property
		inf    classify.Result
		yoy    float64
		hasYoY bool
		lot    float64
		ppsf   float64
		hasLot bool
	}

	items := make([]scored, 0, len(props))
	classCounts := map[string]int{}
	for _, prop := range props {
		inf := classify.Infer(classify.Input{
			Assessed:             prop.CurrentTotal(),
			TaxLevy:              prop.TaxLevy,
			ZoningClassification: prop.ZoningClassification,
			ZoningDistrict:       prop.ZoningDistrict,
			LegalType:            prop.LegalType,
		}, p.Classify)
		classCounts[inf.Class]++
		s := scored{prop: prop, inf: inf}
		if prev := prop.PreviousTotal(); prev > 0 && prop.CurrentTotal() > 0 {
			s.yoy = (prop.CurrentTotal() - prev) / prev * 100
			s.hasYoY = true
		}
		if p.ParcelJoin && parcels != nil {
			if area, ok := parcels[prop.LandCoordinate]; ok && area > 0 && prop.CurrentTotal() > 0 {
				s.lot = area
				s.ppsf = prop.CurrentTotal() / area
				s.hasLot = true
			}
		}
		items = append(items, s)
	}

	yoyPeers := map[string][]float64{}
	ppsfPeers := map[string][]float64{}
	classYoY := map[string][]float64{}
	classPPSF := map[string][]float64{}
	for _, s := range items {
		peer := peerKey(s.prop.NeighbourhoodCode, s.inf.Class)
		if s.hasYoY {
			yoyPeers[peer] = append(yoyPeers[peer], s.yoy)
			classYoY[s.inf.Class] = append(classYoY[s.inf.Class], s.yoy)
		}
		if s.hasLot {
			ppsfPeers[peer] = append(ppsfPeers[peer], s.ppsf)
			classPPSF[s.inf.Class] = append(classPPSF[s.inf.Class], s.ppsf)
		}
	}
	yoyMedian := medianMap(yoyPeers)
	ppsfMedian := medianMap(ppsfPeers)
	classYoYMedian := medianMap(classYoY)
	classPPSFMedian := medianMap(classPPSF)

	var flagged []Row
	targetCount := 0
	flaggedBefore := 0
	excludedNewConstruction := 0
	excludedMinAssessed := 0
	excludedMinSavings := 0
	for _, s := range items {
		target := classify.IsTarget(s.inf.Class, s.prop.ZoningClassification, s.prop.ZoningDistrict, s.prop.CurrentTotal(), p.HighValueClass1Threshold)
		if target {
			targetCount++
		}

		peer := peerKey(s.prop.NeighbourhoodCode, s.inf.Class)
		peerYoY, yoyN := medianAndCount(yoyMedian, yoyPeers, peer)
		if yoyN < p.MinPeerGroupSize {
			peerYoY = classYoYMedian[s.inf.Class]
		}
		peerPPSF, ppsfN := medianAndCount(ppsfMedian, ppsfPeers, peer)
		if ppsfN < p.MinPeerGroupSize {
			peerPPSF = classPPSFMedian[s.inf.Class]
		}

		var reasons []string
		yoyExcess := 0.0
		if s.hasYoY {
			yoyExcess = s.yoy - peerYoY
			if target && yoyExcess >= p.YoYExcessThresholdPct {
				reasons = append(reasons, fmt.Sprintf("yoy_excess_%.2fpct", yoyExcess))
			}
		}
		equityGap := 0.0
		if s.hasLot && peerPPSF > 0 {
			equityGap = (s.ppsf - peerPPSF) / peerPPSF * 100
			if target && equityGap >= p.EquityGapThresholdPct {
				reasons = append(reasons, fmt.Sprintf("equity_gap_%.2fpct", equityGap))
			}
		}
		if s.inf.SplitClassAnomaly {
			reasons = append(reasons, "split_class_anomaly")
		}
		if !target && !s.inf.SplitClassAnomaly {
			continue
		}
		if len(reasons) == 0 {
			continue
		}

		over := overassessment(s.prop, s.hasYoY, peerYoY, s.hasLot, s.lot, peerPPSF, reasons)
		mill, class1 := savingsRate(s.inf.Class, p)
		reduced := s.prop.CurrentTotal() - over
		savings := tax.Year1Savings(s.prop.CurrentTotal(), reduced, mill, class1, p.SavingsAST)

		flaggedBefore++
		mode := p.Filters.mode()
		if mode != NewConstructionOff && IsNewConstruction(s.prop, p.Filters) {
			if mode == NewConstructionExclude {
				excludedNewConstruction++
				continue
			}
			reasons = append(reasons, "new_construction")
		}
		if p.Filters.MinAssessedValue > 0 && s.prop.CurrentTotal() < p.Filters.MinAssessedValue {
			excludedMinAssessed++
			continue
		}
		if p.Filters.MinEstSavings > 0 && savings < p.Filters.MinEstSavings {
			excludedMinSavings++
			continue
		}

		row := Row{
			Key:                         s.prop.Key(),
			InferredClass:               s.inf.Class,
			EffectiveMillRate:           s.inf.EffectiveMillRate,
			ZoningClassification:        s.prop.ZoningClassification,
			PID:                         s.prop.PID,
			Folio:                       s.prop.Folio,
			Address:                     s.prop.Address(),
			NeighbourhoodCode:           s.prop.NeighbourhoodCode,
			ZoningDistrict:              s.prop.ZoningDistrict,
			LegalType:                   s.prop.LegalType,
			CurrentLandValue:            s.prop.CurrentLandValue,
			CurrentImprovementValue:     s.prop.CurrentImprovementValue,
			CurrentTotalValue:           s.prop.CurrentTotal(),
			PreviousLandValue:           s.prop.PreviousLandValue,
			PreviousImprovementValue:    s.prop.PreviousImprovementValue,
			PreviousTotalValue:          s.prop.PreviousTotal(),
			YoYPct:                      s.yoy,
			PeerMedianYoYPct:            peerYoY,
			YoYExcessPct:                yoyExcess,
			LotSqFt:                     s.lot,
			DollarsPerLotSqFt:           s.ppsf,
			PeerMedianDollarsPerLotSqFt: peerPPSF,
			EquityGapPct:                equityGap,
			SplitClassAnomaly:           s.inf.SplitClassAnomaly,
			EstYear1TaxSavings:          savings,
			FlagReasons:                 strings.Join(reasons, ";"),
			TaxLevy:                     s.prop.TaxLevy,
			RunTimestamp:                ts,
		}
		flagged = append(flagged, row)
	}

	sort.Slice(flagged, func(i, j int) bool {
		if flagged[i].EstYear1TaxSavings == flagged[j].EstYear1TaxSavings {
			return flagged[i].Folio < flagged[j].Folio
		}
		return flagged[i].EstYear1TaxSavings > flagged[j].EstYear1TaxSavings
	})

	sampleN := 5
	if len(flagged) < sampleN {
		sampleN = len(flagged)
	}
	return flagged, Summary{
		Properties:               len(props),
		ClassCounts:              classCounts,
		TargetCount:              targetCount,
		FlaggedBeforeFilters:     flaggedBefore,
		ExcludedNewConstruction:  excludedNewConstruction,
		ExcludedMinAssessedValue: excludedMinAssessed,
		ExcludedMinEstSavings:    excludedMinSavings,
		FlaggedCount:             len(flagged),
		ParcelJoin:               p.ParcelJoin,
		History:                  p.History,
		Sample:                   append([]Row(nil), flagged[:sampleN]...),
	}
}

func Header(parcelJoin, history bool, reportYear int) []string {
	h := []string{
		"inferred_class",
		"effective_mill_rate",
		"zoning_classification",
		"pid",
		"folio",
		"address",
		"neighbourhood_code",
		"zoning_district",
		"legal_type",
		"current_land_value",
		"current_improvement_value",
		"current_total_value",
		"previous_land_value",
		"previous_improvement_value",
		"previous_total_value",
		"yoy_pct",
		"peer_median_yoy_pct",
		"yoy_excess_pct",
	}
	if parcelJoin {
		h = append(h,
			"lot_sqft",
			"dollars_per_lot_sqft",
			"peer_median_dollars_per_lot_sqft",
			"equity_gap_pct",
		)
	}
	h = append(h,
		"split_class_anomaly",
		"est_year1_tax_savings",
		"flag_reasons",
		"tax_levy",
		"run_timestamp",
	)
	if history {
		y := reportYear
		if y <= 0 {
			y = 2026
		}
		h = append(h,
			fmt.Sprintf("val_%d", y-2),
			fmt.Sprintf("val_%d", y-1),
			fmt.Sprintf("val_%d", y),
			"3yr_change_pct",
			fmt.Sprintf("imp_%d", y-2),
			fmt.Sprintf("imp_%d", y-1),
			fmt.Sprintf("tax_%d", y-2),
			fmt.Sprintf("tax_%d", y-1),
		)
	}
	h = append(h, "Business Name", "Business Type", "Phone", "Website", "Source")
	return h
}

func (r Row) Values(parcelJoin, history bool) []string {
	vals := []string{
		r.InferredClass,
		formatFloat(r.EffectiveMillRate, 5),
		r.ZoningClassification,
		r.PID,
		r.Folio,
		r.Address,
		r.NeighbourhoodCode,
		r.ZoningDistrict,
		r.LegalType,
		formatFloat(r.CurrentLandValue, 2),
		formatFloat(r.CurrentImprovementValue, 2),
		formatFloat(r.CurrentTotalValue, 2),
		formatFloat(r.PreviousLandValue, 2),
		formatFloat(r.PreviousImprovementValue, 2),
		formatFloat(r.PreviousTotalValue, 2),
		formatFloat(r.YoYPct, 4),
		formatFloat(r.PeerMedianYoYPct, 4),
		formatFloat(r.YoYExcessPct, 4),
	}
	if parcelJoin {
		vals = append(vals,
			formatFloat(r.LotSqFt, 2),
			formatFloat(r.DollarsPerLotSqFt, 2),
			formatFloat(r.PeerMedianDollarsPerLotSqFt, 2),
			formatFloat(r.EquityGapPct, 4),
		)
	}
	vals = append(vals,
		fmt.Sprintf("%t", r.SplitClassAnomaly),
		formatFloat(r.EstYear1TaxSavings, 2),
		r.FlagReasons,
		formatFloat(r.TaxLevy, 2),
		r.RunTimestamp,
	)
	if history {
		vals = append(vals,
			formatOptionalFloat(r.Val2024, r.HasVal2024, 2),
			formatOptionalFloat(r.Val2025, r.HasVal2025, 2),
			formatFloat(r.Val2026, 2),
			formatOptionalFloat(r.Change3YrPct, r.HasChange3Yr, 4),
			formatOptionalFloat(r.Imp2024, r.HasImp2024, 2),
			formatOptionalFloat(r.Imp2025, r.HasImp2025, 2),
			formatOptionalFloat(r.Tax2024, r.HasTax2024, 2),
			formatOptionalFloat(r.Tax2025, r.HasTax2025, 2),
		)
	}
	vals = append(vals, r.BusinessName, r.BusinessType, r.Phone, r.Website, r.Source)
	return vals
}

func formatOptionalFloat(v float64, ok bool, decimals int) string {
	if !ok {
		return ""
	}
	return formatFloat(v, decimals)
}

func peerKey(neighbourhood, class string) string {
	return neighbourhood + "|" + class
}

func medianMap(groups map[string][]float64) map[string]float64 {
	out := make(map[string]float64, len(groups))
	for k, vals := range groups {
		out[k] = Median(vals)
	}
	return out
}

func medianAndCount(medians map[string]float64, groups map[string][]float64, key string) (float64, int) {
	return medians[key], len(groups[key])
}

func Median(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	cp := append([]float64(nil), vals...)
	sort.Float64s(cp)
	mid := len(cp) / 2
	if len(cp)%2 == 1 {
		return cp[mid]
	}
	return (cp[mid-1] + cp[mid]) / 2
}

func overassessment(prop opendata.Property, hasYoY bool, peerYoY float64, hasLot bool, lot, peerPPSF float64, reasons []string) float64 {
	current := prop.CurrentTotal()
	var over float64
	joined := strings.Join(reasons, ";")
	if hasYoY && strings.Contains(joined, "yoy_excess") {
		implied := prop.PreviousTotal() * (1 + peerYoY/100)
		if current > implied {
			over = math.Max(over, current-implied)
		}
	}
	if hasLot && peerPPSF > 0 && strings.Contains(joined, "equity_gap") {
		implied := peerPPSF * lot
		if current > implied {
			over = math.Max(over, current-implied)
		}
	}
	if over == 0 && strings.Contains(joined, "split_class_anomaly") {
		// Split-class appeals often recover the commercial/residential allocation gap.
		// Use a conservative 10% assessed-value challenge when no equity/YoY excess is present.
		over = current * 0.10
	}
	if over > current {
		over = current
	}
	return over
}

func savingsRate(class string, p Params) (float64, bool) {
	switch class {
	case classify.Class5:
		return p.SavingsMillClass5, false
	case classify.Class6:
		return p.SavingsMillClass6, false
	case classify.SplitClass:
		return (p.SavingsMillClass1 + p.SavingsMillClass6) / 2, true
	default:
		return p.SavingsMillClass1, true
	}
}

func formatFloat(v float64, decimals int) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return ""
	}
	return fmt.Sprintf("%.*f", decimals, v)
}
