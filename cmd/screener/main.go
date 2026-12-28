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
	flag.StringVar(&args.CSVPath, "csv", "", "local property-tax-report CSV path")
	flag.StringVar(&args.ParcelCSVPath, "parcel-csv", "", "local property-parcel-polygons CSV path")
	flag.IntVar(&args.ReportYear, "report-year", 0, "property-tax-report year")
	flag.IntVar(&args.BatchSize, "batch-size", 0, "Google Sheets write batch size")
	flag.Parse()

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
