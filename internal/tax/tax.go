package tax

import "math"

type Brackets struct {
	ThresholdLow  float64
	ThresholdHigh float64
	RateLow       float64
	RateHigh      float64
}

func AdditionalSchoolTax(assessed float64, b Brackets) float64 {
	if assessed <= b.ThresholdLow || b.ThresholdLow <= 0 {
		return 0
	}
	lowSlice := math.Min(assessed, b.ThresholdHigh) - b.ThresholdLow
	if lowSlice < 0 {
		lowSlice = 0
	}
	tax := lowSlice * b.RateLow
	if assessed > b.ThresholdHigh {
		tax += (assessed - b.ThresholdHigh) * b.RateHigh
	}
	return tax
}

func PropertyTax(assessed, millRate float64, class1 bool, b Brackets) float64 {
	if assessed <= 0 {
		return 0
	}
	levy := assessed * millRate / 1000
	if class1 {
		levy += AdditionalSchoolTax(assessed, b)
	}
	return levy
}

func Year1Savings(currentValue, reducedValue, millRate float64, class1 bool, b Brackets) float64 {
	if currentValue <= 0 {
		return 0
	}
	if reducedValue < 0 {
		reducedValue = 0
	}
	if reducedValue > currentValue {
		reducedValue = currentValue
	}
	savings := PropertyTax(currentValue, millRate, class1, b) - PropertyTax(reducedValue, millRate, class1, b)
	if savings < 0 {
		return 0
	}
	return savings
}

func EffectiveMillRate(levy, assessed float64) float64 {
	if assessed <= 0 {
		return 0
	}
	return levy / assessed * 1000
}
