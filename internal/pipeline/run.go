package pipeline

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/skyred/bc-assessment-screener/internal/classify"
	"github.com/skyred/bc-assessment-screener/internal/config"
	"github.com/skyred/bc-assessment-screener/internal/opendata"
	"github.com/skyred/bc-assessment-screener/internal/screen"
	"github.com/skyred/bc-assessment-screener/internal/sheets"
	"github.com/skyred/bc-assessment-screener/internal/tax"
)

type Options struct {
	HTTPClient       *http.Client
	Sheets           *sheets.Client
	StopAfterBatches int
	Out              io.Writer
}

type Result struct {
	Summary screen.Summary
	Flagged []screen.Row
	Write   sheets.WriteResult
}

func Run(cfg *config.Config, opt Options) (Result, error) {
	out := opt.Out
	if out == nil {
		out = io.Discard
	}

	props, err := opendata.LoadProperties(cfg.CSVPath, cfg.ResolvedDataURL())
	if err != nil {
		return Result{}, err
	}

	var parcels opendata.ParcelAreas
	if cfg.EnableParcelJoin {
		parcels, err = opendata.LoadParcelAreas(cfg.ParcelCSVPath, cfg.ParcelDataURL)
		if err != nil {
			return Result{}, fmt.Errorf("parcel join: %w", err)
		}
		fmt.Fprintf(out, "loaded %d parcel polygons\n", len(parcels))
	}

	params := screen.Params{
		Classify: classify.Params{
			MillRateClass1: cfg.MillRateClass1,
			MillRateClass5: cfg.MillRateClass5,
			MillRateClass6: cfg.MillRateClass6,
			AST: tax.Brackets{
				ThresholdLow:  cfg.ASTThresholdLow,
				ThresholdHigh: cfg.ASTThresholdHigh,
				RateLow:       cfg.InferASTRateLow,
				RateHigh:      cfg.InferASTRateHigh,
			},
			LandUtilityAllowance:   cfg.LandUtilityAllowance,
			StrataUtilityAllowance: cfg.StrataUtilityAllowance,
			RelTol:                 cfg.ClassMatchRelTol,
			AbsTol:                 cfg.ClassMatchAbsTol,
		},
		SavingsMillClass1: cfg.MillRateClass1,
		SavingsMillClass5: cfg.MillRateClass5,
		SavingsMillClass6: cfg.MillRateClass6,
		SavingsAST: tax.Brackets{
			ThresholdLow:  cfg.ASTThresholdLow,
			ThresholdHigh: cfg.ASTThresholdHigh,
			RateLow:       cfg.ASTRateLow,
			RateHigh:      cfg.ASTRateHigh,
		},
		YoYExcessThresholdPct:    cfg.YoYExcessThresholdPct,
		EquityGapThresholdPct:    cfg.EquityGapThresholdPct,
		MinPeerGroupSize:         cfg.MinPeerGroupSize,
		HighValueClass1Threshold: cfg.HighValueClass1Threshold,
		ParcelJoin:               cfg.EnableParcelJoin,
	}

	flagged, summary := screen.Screen(props, parcels, params)
	printSummary(out, cfg, summary)

	result := Result{Summary: summary, Flagged: flagged}
	if cfg.DryRun {
		return result, nil
	}

	client := opt.Sheets
	if client == nil {
		tokens, err := tokenSource(cfg, opt.HTTPClient)
		if err != nil {
			return result, err
		}
		client = sheets.NewClient(opt.HTTPClient, cfg.SheetsBaseURL, cfg.GoogleSheetID, tokens)
	}

	write, err := sheets.WriteFlagged(client, flagged, sheets.WriteOptions{
		ResultsTab:       cfg.ResultsTab,
		CheckpointTab:    cfg.CheckpointTab,
		BatchSize:        cfg.BatchSize,
		FullRerun:        cfg.FullRerun,
		ParcelJoin:       cfg.EnableParcelJoin,
		StopAfterBatches: opt.StopAfterBatches,
	})
	result.Write = write
	if err != nil {
		return result, err
	}
	fmt.Fprintln(out, sheets.FormatWriteResult(write))
	return result, nil
}

func tokenSource(cfg *config.Config, httpClient *http.Client) (sheets.TokenSource, error) {
	if len(cfg.ServiceAccountJSON) > 0 {
		return sheets.ServiceAccountSource(cfg.ServiceAccountJSON, httpClient)
	}
	return sheets.RefreshTokenSource(cfg.GoogleClientID, cfg.GoogleClientSecret, cfg.GoogleRefreshToken, cfg.OAuthTokenURL, httpClient), nil
}

func printSummary(out io.Writer, cfg *config.Config, summary screen.Summary) {
	fmt.Fprintf(out, "properties: %d\n", summary.Properties)
	fmt.Fprintf(out, "report_year: %d  tax_year: %d  parcel_join: %t\n", cfg.ReportYear, cfg.TaxYear, cfg.EnableParcelJoin)
	fmt.Fprintln(out, "inferred_class distribution:")
	keys := make([]string, 0, len(summary.ClassCounts))
	for k := range summary.ClassCounts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(out, "  %s: %d\n", k, summary.ClassCounts[k])
	}
	fmt.Fprintf(out, "target properties: %d\n", summary.TargetCount)
	fmt.Fprintf(out, "flagged properties: %d\n", summary.FlaggedCount)
	if len(summary.Sample) == 0 {
		return
	}
	fmt.Fprintln(out, "sample flagged rows:")
	for _, row := range summary.Sample {
		fmt.Fprintf(out, "  %s | %s | %s | yoy_excess=%.2f | savings=%.2f | %s\n",
			empty(row.PID, row.Folio), row.InferredClass, row.Address, row.YoYExcessPct, row.EstYear1TaxSavings, row.FlagReasons)
	}
}

func empty(pid, folio string) string {
	if strings.TrimSpace(pid) != "" {
		return pid
	}
	return folio
}
