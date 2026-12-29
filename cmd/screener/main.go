package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/skyred/bc-assessment-screener/internal/config"
	"github.com/skyred/bc-assessment-screener/internal/pipeline"
)

func main() {
	args := config.Args{}
	flag.BoolVar(&args.DryRun, "dry-run", false, "run screening and print summary without writing Google Sheets")
	flag.BoolVar(&args.FullRerun, "full-rerun", false, "clear results and checkpoint tabs, then screen from the start")
	flag.BoolVar(&args.WithParcels, "with-parcels", false, "join parcel polygons for lot area and $/lot sq ft equity gaps")
	flag.BoolVar(&args.NoHistory, "no-history", false, "skip 3-year history join for flagged rows")
	flag.BoolVar(&args.NoOSM, "no-osm", false, "disable OpenStreetMap business enrichment")
	flag.StringVar(&args.CSVPath, "csv", "", "local property-tax-report CSV path")
	flag.StringVar(&args.ParcelCSVPath, "parcel-csv", "", "local property-parcel-polygons CSV path")
	flag.StringVar(&args.ExportCSV, "export-csv", "", "write flagged rows to a local CSV file")
	flag.StringVar(&args.PlacesCache, "places-cache", "", "local Places enrichment cache file")
	flag.IntVar(&args.ReportYear, "report-year", 0, "property-tax-report year")
	flag.IntVar(&args.BatchSize, "batch-size", 0, "Google Sheets write batch size")
	minSavings := flag.Float64("min-est-savings", -1, "minimum estimated Year-1 savings in dollars (0 disables)")
	minAssessed := flag.Float64("min-assessed-value", -1, "minimum current assessed value in dollars (0 disables)")
	placesLimit := flag.Int("places-limit", -1, "max live Google Places API calls (0 disables calls)")
	osmLimit := flag.Int("osm-limit", -1, "max live OpenStreetMap lookups (0 disables lookups)")
	flag.Parse()
	if minSavings != nil && *minSavings >= 0 {
		args.MinEstSavings = minSavings
	}
	if minAssessed != nil && *minAssessed >= 0 {
		args.MinAssessedValue = minAssessed
	}
	if placesLimit != nil && *placesLimit >= 0 {
		args.PlacesLimit = placesLimit
	}
	if osmLimit != nil && *osmLimit >= 0 {
		args.OSMLimit = osmLimit
	}

	cfg, err := config.Load(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		os.Exit(1)
	}
	if _, err := pipeline.Run(cfg, pipeline.Options{Out: os.Stdout}); err != nil {
		fmt.Fprintf(os.Stderr, "run error: %v\n", err)
		os.Exit(1)
	}
}
