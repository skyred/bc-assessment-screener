package opendata

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseHistoryByPIDKeepsOnlyRequested(t *testing.T) {
	path := filepath.Join("..", "..", "testdata", "property-tax-report-2024-sample.csv")
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	got, err := ParseHistoryByPID(f, map[string]struct{}{"YOY-OUT": {}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d records want 1: %+v", len(got), got)
	}
	rec, ok := got["YOY-OUT"]
	if !ok {
		t.Fatalf("missing YOY-OUT: %+v", got)
	}
	if rec.Total != 960_000 || rec.Imp != 480_000 || rec.Tax != 11000 {
		t.Fatalf("unexpected history %+v", rec)
	}
	if _, ok := got["C6-COM"]; ok {
		t.Fatalf("should not retain unrequested PID")
	}
}
