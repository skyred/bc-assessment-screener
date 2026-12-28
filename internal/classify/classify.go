package classify

import (
	"math"
	"strings"

	"github.com/skyred/bc-assessment-screener/internal/tax"
)

const (
	Class1     = "Class 1 (Residential)"
	Class5     = "Class 5 (Light Industry)"
	Class6     = "Class 6 (Business/Other)"
	SplitClass = "Split-Class Candidate (Class 1/6)"
	Unknown    = "Unknown"
)

type Input struct {
	Assessed             float64
	TaxLevy              float64
	ZoningClassification string
	ZoningDistrict       string
	LegalType            string
}

type Params struct {
	MillRateClass1         float64
	MillRateClass5         float64
	MillRateClass6         float64
	AST                    tax.Brackets
	LandUtilityAllowance   float64
	StrataUtilityAllowance float64
	RelTol                 float64
	AbsTol                 float64
}

type Result struct {
	Class              string
	EffectiveMillRate  float64
	ExpectedClass1Levy float64
	SplitClassAnomaly  bool
}

func Infer(in Input, p Params) Result {
	mill := tax.EffectiveMillRate(in.TaxLevy, in.Assessed)
	out := Result{Class: Unknown, EffectiveMillRate: mill}
	if in.Assessed <= 0 || in.TaxLevy <= 0 {
		return out
	}

	ast := tax.AdditionalSchoolTax(in.Assessed, p.AST)
	exp1AST := in.Assessed*p.MillRateClass1/1000 + ast
	exp1NoAST := in.Assessed * p.MillRateClass1 / 1000
	exp5 := in.Assessed * p.MillRateClass5 / 1000
	exp6 := in.Assessed * p.MillRateClass6 / 1000
	out.ExpectedClass1Levy = exp1AST

	utilMax := p.LandUtilityAllowance
	if strings.EqualFold(in.LegalType, "STRATA") {
		utilMax = p.StrataUtilityAllowance
	}

	zoning := strings.ToLower(strings.TrimSpace(in.ZoningClassification))
	tight5 := tightFits(in.TaxLevy, exp5, p)
	tight6 := tightFits(in.TaxLevy, exp6, p)
	tight1 := tightFits(in.TaxLevy, exp1AST, p) || (ast > 0 && tightFits(in.TaxLevy, exp1NoAST, p))

	switch {
	case tight5 || tight6:
		out.Class = pickClass56(tight5, tight6, zoning)
	case tight1:
		out.Class = Class1
	default:
		c1Score, c1OK := matchScore(in.TaxLevy, exp1AST, utilMax, p)
		if ast > 0 {
			if score, ok := matchScore(in.TaxLevy, exp1NoAST, utilMax, p); ok && (!c1OK || score < c1Score) {
				c1Score, c1OK = score, true
			}
		}
		c5Score, c5OK := matchScore(in.TaxLevy, exp5, utilMax, p)
		c6Score, c6OK := matchScore(in.TaxLevy, exp6, utilMax, p)
		switch {
		case c1OK && !c5OK && !c6OK:
			out.Class = Class1
		case c5OK && !c1OK && !c6OK:
			out.Class = Class5
		case c6OK && !c1OK && !c5OK:
			out.Class = Class6
		case c5OK || c6OK || c1OK:
			out.Class = bestLooseClass(c1OK, c1Score, c5OK, c5Score, c6OK, c6Score, zoning)
		default:
			class1Ceiling := ceiling(exp1AST, utilMax, p)
			if ast > 0 {
				if noASTCeil := ceiling(exp1NoAST, utilMax, p); noASTCeil > class1Ceiling {
					class1Ceiling = noASTCeil
				}
			}
			class56Floor := math.Min(floor(exp5, p), floor(exp6, p))
			if in.TaxLevy > class1Ceiling && in.TaxLevy < class56Floor {
				out.Class = SplitClass
			}
		}
	}

	if zoningMismatch(out.Class, zoning, in.LegalType) {
		out.Class = SplitClass
	}
	out.SplitClassAnomaly = out.Class == SplitClass || zoningMismatch(out.Class, zoning, in.LegalType)
	if out.Class == SplitClass {
		out.SplitClassAnomaly = true
	}
	return out
}

func tightFits(levy, expected float64, p Params) bool {
	if expected <= 0 {
		return false
	}
	tol := expected*p.RelTol + p.AbsTol
	return math.Abs(levy-expected) <= tol
}

func matchScore(levy, expected, utilMax float64, p Params) (float64, bool) {
	if expected <= 0 {
		return 0, false
	}
	tol := expected*p.RelTol + p.AbsTol
	residual := levy - expected
	if residual < -tol || residual > utilMax+tol {
		return 0, false
	}
	if residual < 0 {
		return -residual, true
	}
	if residual <= utilMax {
		return residual, true
	}
	return residual - utilMax, true
}

func pickClass56(tight5, tight6 bool, zoning string) string {
	if tight5 && !tight6 {
		return Class5
	}
	if tight6 && !tight5 {
		return Class6
	}
	if strings.Contains(zoning, "industrial") {
		return Class5
	}
	return Class6
}

func bestLooseClass(c1OK bool, c1Score float64, c5OK bool, c5Score float64, c6OK bool, c6Score float64, zoning string) string {
	best := Unknown
	bestScore := math.MaxFloat64
	if c1OK {
		best, bestScore = Class1, c1Score
	}
	if c5OK && c5Score < bestScore {
		best, bestScore = Class5, c5Score
	}
	if c6OK && c6Score < bestScore {
		best, bestScore = Class6, c6Score
	}
	if c5OK && c6OK && (!c1OK || (c5Score <= c1Score && c6Score <= c1Score)) {
		return pickClass56(true, true, zoning)
	}
	if best == Unknown {
		return Class1
	}
	return best
}

func floor(expected float64, p Params) float64 {
	return expected*(1-p.RelTol) - p.AbsTol
}

func ceiling(expected, utilMax float64, p Params) float64 {
	return expected*(1+p.RelTol) + p.AbsTol + utilMax
}

func zoningMismatch(class, zoning, legalType string) bool {
	if class != Class1 {
		return false
	}
	if strings.EqualFold(legalType, "STRATA") {
		return false
	}
	return strings.Contains(zoning, "commercial") || strings.Contains(zoning, "industrial")
}

func IsResidentialRental(zoningClassification, zoningDistrict string) bool {
	z := strings.ToLower(zoningClassification + " " + zoningDistrict)
	return strings.Contains(z, "rental") || strings.Contains(z, "rr-")
}

func IsTarget(class, zoningClassification, zoningDistrict string, assessed, highValueThreshold float64) bool {
	switch class {
	case Class5, Class6, SplitClass:
		return true
	case Class1:
		if IsResidentialRental(zoningClassification, zoningDistrict) {
			return true
		}
		return assessed >= highValueThreshold
	default:
		return IsResidentialRental(zoningClassification, zoningDistrict)
	}
}
