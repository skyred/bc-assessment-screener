package opendata

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseVancouverOpenDataCSV(t *testing.T) {
	path := filepath.Join("..", "..", "testdata", "property-tax-report-sample.csv")
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	props, err := ParseProperties(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(props) != 12 {
		t.Fatalf("got %d rows want 12", len(props))
	}
	first := props[0]
	if first.PID != "027-602-265" {
		t.Fatalf("pid %q", first.PID)
	}
	if first.Folio != "148608030093" {
		t.Fatalf("folio %q", first.Folio)
	}
	if first.LandCoordinate != "14860803" {
		t.Fatalf("land_coordinate %q", first.LandCoordinate)
	}
	if first.ZoningClassification != "Comprehensive Development" {
		t.Fatalf("zoning_classification %q", first.ZoningClassification)
	}
	if first.CurrentLandValue != 643000 || first.CurrentImprovementValue != 247000 {
		t.Fatalf("values land=%v imp=%v", first.CurrentLandValue, first.CurrentImprovementValue)
	}
	if first.TaxLevy != 2993.9 {
		t.Fatalf("tax_levy %v", first.TaxLevy)
	}
	if first.NeighbourhoodCode != "029" {
		t.Fatalf("neighbourhood %q", first.NeighbourhoodCode)
	}
	if first.Address() != "602-1133 HOMER ST V6B 0B1" {
		t.Fatalf("address %q", first.Address())
	}
}

func TestParseBOMAndCommaDelimiter(t *testing.T) {
	csvText := "\ufeffpid,legal_type,folio,land_coordinate,zoning_district,zoning_classification,lot,plan,block,district_lot,from_civic_number,to_civic_number,street_name,property_postal_code,narrative_legal_line1,narrative_legal_line2,narrative_legal_line3,narrative_legal_line4,narrative_legal_line5,current_land_value,current_improvement_value,tax_assessment_year,previous_land_value,previous_improvement_value,year_built,big_improvement_year,tax_levy,neighbourhood_code,report_year,note\n" +
		"027-602-265,STRATA,148608030093,14860803,DD,Comprehensive Development,93,BCS3027,,541,602,1133,HOMER ST,V6B 0B1,LOT 93,\"541 NWD GROUP 1, TOGETHER WITH AN\",INTEREST,UNIT,FORM,643000,247000,2026,630000,242000,2008,2008,2993.9,029,2026,\n"
	props, err := ParseProperties(strings.NewReader(csvText))
	if err != nil {
		t.Fatal(err)
	}
	if len(props) != 1 || props[0].PID != "027-602-265" || props[0].TaxLevy != 2993.9 {
		t.Fatalf("comma/BOM parse failed: %+v", props)
	}
}

func TestParseParcelArea(t *testing.T) {
	path := filepath.Join("..", "..", "testdata", "property-parcel-polygons-sample.csv")
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	areas, err := ParseParcelAreas(f)
	if err != nil {
		t.Fatal(err)
	}
	area, ok := areas["10000010"]
	if !ok || area <= 0 {
		t.Fatalf("expected lot area for 10000010, got %v ok=%t", area, ok)
	}
}
