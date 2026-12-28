package opendata

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"
)

type Property struct {
	PID                      string
	LegalType                string
	Folio                    string
	LandCoordinate           string
	ZoningDistrict           string
	ZoningClassification     string
	Lot                      string
	Plan                     string
	Block                    string
	DistrictLot              string
	FromCivicNumber          string
	ToCivicNumber            string
	StreetName               string
	PropertyPostalCode       string
	CurrentLandValue         float64
	CurrentImprovementValue  float64
	TaxAssessmentYear        string
	PreviousLandValue        float64
	PreviousImprovementValue float64
	YearBuilt                string
	BigImprovementYear       string
	TaxLevy                  float64
	NeighbourhoodCode        string
	ReportYear               string
	Note                     string
}

func (p Property) CurrentTotal() float64 {
	return p.CurrentLandValue + p.CurrentImprovementValue
}

func (p Property) PreviousTotal() float64 {
	return p.PreviousLandValue + p.PreviousImprovementValue
}

func (p Property) Address() string {
	civic := strings.TrimSpace(p.FromCivicNumber)
	if civic == "" {
		civic = strings.TrimSpace(p.ToCivicNumber)
	} else if to := strings.TrimSpace(p.ToCivicNumber); to != "" && to != civic {
		civic = civic + "-" + to
	}
	parts := make([]string, 0, 3)
	if civic != "" {
		parts = append(parts, civic)
	}
	if s := strings.TrimSpace(p.StreetName); s != "" {
		parts = append(parts, s)
	}
	if z := strings.TrimSpace(p.PropertyPostalCode); z != "" {
		parts = append(parts, z)
	}
	return strings.Join(parts, " ")
}

func (p Property) Key() string {
	if f := strings.TrimSpace(p.Folio); f != "" {
		return "folio:" + f
	}
	if pid := strings.TrimSpace(p.PID); pid != "" {
		return "pid:" + pid
	}
	return ""
}

func ParseProperties(r io.Reader) ([]Property, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	text := strings.TrimPrefix(string(data), "\ufeff")
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("empty CSV")
	}
	delim := detectDelimiter(text)
	cr := csv.NewReader(strings.NewReader(text))
	cr.Comma = delim
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	cr.ReuseRecord = false

	header, err := cr.Read()
	if err != nil {
		return nil, fmt.Errorf("read CSV header: %w", err)
	}
	idx := indexHeader(header)
	required := []string{"folio", "current_land_value", "current_improvement_value", "tax_levy"}
	for _, col := range required {
		if _, ok := idx[col]; !ok {
			return nil, fmt.Errorf("CSV missing required column %q", col)
		}
	}

	var out []Property
	line := 1
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		line++
		if err != nil {
			return nil, fmt.Errorf("CSV line %d: %w", line, err)
		}
		p := Property{
			PID:                      field(rec, idx, "pid"),
			LegalType:                field(rec, idx, "legal_type"),
			Folio:                    field(rec, idx, "folio"),
			LandCoordinate:           field(rec, idx, "land_coordinate"),
			ZoningDistrict:           field(rec, idx, "zoning_district"),
			ZoningClassification:     field(rec, idx, "zoning_classification"),
			Lot:                      field(rec, idx, "lot"),
			Plan:                     field(rec, idx, "plan"),
			Block:                    field(rec, idx, "block"),
			DistrictLot:              field(rec, idx, "district_lot"),
			FromCivicNumber:          field(rec, idx, "from_civic_number"),
			ToCivicNumber:            field(rec, idx, "to_civic_number"),
			StreetName:               field(rec, idx, "street_name"),
			PropertyPostalCode:       field(rec, idx, "property_postal_code"),
			CurrentLandValue:         parseFloat(field(rec, idx, "current_land_value")),
			CurrentImprovementValue:  parseFloat(field(rec, idx, "current_improvement_value")),
			TaxAssessmentYear:        field(rec, idx, "tax_assessment_year"),
			PreviousLandValue:        parseFloat(field(rec, idx, "previous_land_value")),
			PreviousImprovementValue: parseFloat(field(rec, idx, "previous_improvement_value")),
			YearBuilt:                field(rec, idx, "year_built"),
			BigImprovementYear:       field(rec, idx, "big_improvement_year"),
			TaxLevy:                  parseFloat(field(rec, idx, "tax_levy")),
			NeighbourhoodCode:        field(rec, idx, "neighbourhood_code"),
			ReportYear:               field(rec, idx, "report_year"),
			Note:                     field(rec, idx, "note"),
		}
		out = append(out, p)
	}
	return out, nil
}

func detectDelimiter(text string) rune {
	first := text
	if i := strings.IndexAny(text, "\r\n"); i >= 0 {
		first = text[:i]
	}
	semicolons := strings.Count(first, ";")
	commas := strings.Count(first, ",")
	if semicolons > commas {
		return ';'
	}
	return ','
}

func indexHeader(header []string) map[string]int {
	idx := make(map[string]int, len(header))
	for i, h := range header {
		key := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))
		key = strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) {
				return '_'
			}
			return r
		}, key)
		idx[key] = i
	}
	return idx
}

func field(rec []string, idx map[string]int, name string) string {
	i, ok := idx[name]
	if !ok || i < 0 || i >= len(rec) {
		return ""
	}
	return strings.TrimSpace(rec[i])
}

func parseFloat(s string) float64 {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", ""))
	if s == "" {
		return 0
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return n
}
