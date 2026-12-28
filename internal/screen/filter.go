package screen

import (
	"strconv"
	"strings"

	"github.com/skyred/bc-assessment-screener/internal/opendata"
)

const (
	NewConstructionExclude = "exclude"
	NewConstructionTag     = "tag"
	NewConstructionOff     = "off"
)

type FilterParams struct {
	NewConstructionMode         string
	NewConstructionImpRatio     float64
	NewConstructionBlankYBRatio float64
	NewConstructionLowPrevImp   float64
	NewConstructionImpShare     float64
	NewConstructionRecentYears  int
	ReportYear                  int
	MinEstSavings               float64
	MinAssessedValue            float64
}

func (p FilterParams) mode() string {
	switch strings.ToLower(strings.TrimSpace(p.NewConstructionMode)) {
	case NewConstructionTag, "include":
		return NewConstructionTag
	case NewConstructionOff, "include-silent", "false", "0", "disable", "disabled":
		return NewConstructionOff
	default:
		return NewConstructionExclude
	}
}

func IsNewConstruction(prop opendata.Property, p FilterParams) bool {
	prevImp := prop.PreviousImprovementValue
	currImp := prop.CurrentImprovementValue
	if currImp <= prevImp {
		return false
	}
	prevTotal := prop.PreviousTotal()
	currTotal := prop.CurrentTotal()
	if prevTotal <= 0 || currTotal <= prevTotal {
		return false
	}
	impDelta := currImp - prevImp
	totalDelta := currTotal - prevTotal
	impShareMin := p.NewConstructionImpShare
	if impShareMin <= 0 {
		impShareMin = 0.60
	}
	if impDelta/totalDelta < impShareMin {
		return false
	}

	ratio := impRatio(prevImp, currImp)
	lowPrevMax := p.NewConstructionLowPrevImp
	if lowPrevMax <= 0 {
		lowPrevMax = 100_000
	}
	impRatioMin := p.NewConstructionImpRatio
	if impRatioMin <= 0 {
		impRatioMin = 2.0
	}
	blankRatioMin := p.NewConstructionBlankYBRatio
	if blankRatioMin <= 0 {
		blankRatioMin = 1.5
	}

	year, hasYear := parseYearBuilt(prop.YearBuilt)
	recentYears := p.NewConstructionRecentYears
	if recentYears <= 0 {
		recentYears = 3
	}
	reportYear := p.ReportYear
	if reportYear <= 0 {
		reportYear = 2026
	}
	blankOrRecent := !hasYear || year >= reportYear-recentYears

	// Sharp jump off a zero/low improvement base, including teardown/rebuilds
	// whose year_built was never updated.
	if prevImp <= lowPrevMax && (ratio >= impRatioMin || prevImp <= 0) && currImp >= lowPrevMax {
		return true
	}
	// Newly completed buildings often have blank or very recent year_built and
	// an improvement-driven jump from a construction-in-progress base.
	if blankOrRecent && ratio >= blankRatioMin {
		return true
	}
	return false
}

func impRatio(prevImp, currImp float64) float64 {
	if prevImp <= 0 {
		if currImp > 0 {
			return 1e9
		}
		return 1
	}
	return currImp / prevImp
}

func parseYearBuilt(raw string) (int, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1700 || n > 2100 {
		return 0, false
	}
	return n, true
}
