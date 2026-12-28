package screen

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteCSVMatchesHeaderAndRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "flagged.csv")
	rows := []Row{{
		InferredClass:      "Class 6 (Business/Other)",
		PID:                "YOY-OUT",
		Folio:              "F1",
		Address:            "1000 OUTLIER ST",
		EstYear1TaxSavings: 1234.5,
		FlagReasons:        "yoy_excess",
		Val2026:            1_500_000,
		HasVal2024:         true,
		Val2024:            960_000,
		HasChange3Yr:       true,
		Change3YrPct:       56.25,
	}}
	if err := WriteCSV(path, rows, false, true, 2026); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	recs, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 {
		t.Fatalf("got %d csv rows", len(recs))
	}
	header := Header(false, true, 2026)
	if len(recs[0]) != len(header) {
		t.Fatalf("header len %d want %d", len(recs[0]), len(header))
	}
	for i, col := range header {
		if recs[0][i] != col {
			t.Fatalf("header[%d]=%q want %q", i, recs[0][i], col)
		}
	}
	if recs[1][3] != "YOY-OUT" {
		t.Fatalf("pid column %q", recs[1][3])
	}
}
