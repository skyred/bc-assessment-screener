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
	"github.com/skyred/bc-assessment-screener/internal/osm"
	"github.com/skyred/bc-assessment-screener/internal/places"
	"github.com/skyred/bc-assessment-screener/internal/screen"
	"github.com/skyred/bc-assessment-screener/internal/sheets"
	"github.com/skyred/bc-assessment-screener/internal/tax"
)

type Options struct {
	HTTPClient       *http.Client
	Sheets           *sheets.Client
	Places           *places.Client
	OSM              *osm.Client
	StopAfterBatches int
	Out              io.Writer
}

type Result struct {
	Summary screen.Summary
	Flagged []screen.Row
	Write   sheets.WriteResult
	Places  places.Stats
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
		History:                  cfg.EnableHistory,
		Filters: screen.FilterParams{
			NewConstructionMode:         cfg.NewConstructionFilter,
			NewConstructionImpRatio:     cfg.NewConstructionImpRatio,
			NewConstructionBlankYBRatio: cfg.NewConstructionBlankYBRatio,
			NewConstructionLowPrevImp:   cfg.NewConstructionLowPrevImp,
			NewConstructionImpShare:     cfg.NewConstructionImpShare,
			NewConstructionRecentYears:  cfg.NewConstructionRecentYears,
			ReportYear:                  cfg.ReportYear,
			MinEstSavings:               cfg.MinEstSavings,
			MinAssessedValue:            cfg.MinAssessedValue,
		},
	}

	flagged, summary := screen.Screen(props, parcels, params)
	if cfg.EnableHistory {
		matched2024, matched2025, err := attachHistory(cfg, flagged)
		if err != nil {
			return Result{}, err
		}
		summary.History = true
		summary.HistoryMatched2024 = matched2024
		summary.HistoryMatched2025 = matched2025
	}
	printSummary(out, cfg, summary)

	result := Result{Summary: summary, Flagged: flagged}

	var sheetsClient *sheets.Client
	if !cfg.DryRun {
		sheetsClient = opt.Sheets
		if sheetsClient == nil {
			tokens, err := tokenSource(cfg, opt.HTTPClient)
			if err != nil {
				return result, err
			}
			sheetsClient = sheets.NewClient(opt.HTTPClient, cfg.SheetsBaseURL, cfg.GoogleSheetID, tokens)
		}
	}

	placesStats, err := enrichPlaces(cfg, flagged, sheetsClient, opt, out)
	result.Places = placesStats
	result.Flagged = flagged
	if err != nil {
		return result, err
	}

	if cfg.ExportCSV != "" {
		if err := screen.WriteCSV(cfg.ExportCSV, flagged, cfg.EnableParcelJoin, cfg.EnableHistory, cfg.ReportYear); err != nil {
			return result, err
		}
		fmt.Fprintf(out, "exported %d flagged rows to %s\n", len(flagged), cfg.ExportCSV)
	}
	if cfg.DryRun {
		return result, nil
	}

	client := sheetsClient

	write, err := sheets.WriteFlagged(client, flagged, sheets.WriteOptions{
		ResultsTab:       cfg.ResultsTab,
		CheckpointTab:    cfg.CheckpointTab,
		BatchSize:        cfg.BatchSize,
		FullRerun:        cfg.FullRerun,
		ParcelJoin:       cfg.EnableParcelJoin,
		History:          cfg.EnableHistory,
		ReportYear:       cfg.ReportYear,
		StopAfterBatches: opt.StopAfterBatches,
	})
	result.Write = write
	if err != nil {
		return result, err
	}
	fmt.Fprintln(out, sheets.FormatWriteResult(write))
	return result, nil
}

func enrichPlaces(cfg *config.Config, flagged []screen.Row, sheetsClient *sheets.Client, opt Options, out io.Writer) (places.Stats, error) {
	var cacheSheets *sheets.Client
	if !cfg.DryRun {
		cacheSheets = sheetsClient
	}
	cache := places.NewCache(cfg.PlacesCacheFile, cacheSheets, cfg.PlacesCacheTab, 10)
	client := opt.Places
	if strings.TrimSpace(cfg.GooglePlacesAPIKey) != "" && client == nil {
		client = places.NewClient(opt.HTTPClient, cfg.PlacesBaseURL, cfg.GooglePlacesAPIKey)
	}
	osmClient := opt.OSM
	if cfg.EnableOSM && osmClient == nil {
		ua := cfg.OSMUserAgent
		if ua == "" {
			ua = osm.DefaultUserAgent(cfg.OSMContactEmail)
		}
		osmClient = osm.NewClient(opt.HTTPClient, cfg.NominatimURL, cfg.OverpassURL, ua)
	}
	return places.Enrich(flagged, places.EnrichOptions{
		APIKey:    cfg.GooglePlacesAPIKey,
		Limit:     cfg.PlacesLimit,
		Client:    client,
		Cache:     cache,
		Out:       out,
		EnableOSM: cfg.EnableOSM,
		OSMLimit:  cfg.OSMLimit,
		OSM:       osmClient,
	})
}

func attachHistory(cfg *config.Config, flagged []screen.Row) (int, int, error) {
	pids := map[string]struct{}{}
	for _, row := range flagged {
		if pid := strings.TrimSpace(row.PID); pid != "" {
			pids[pid] = struct{}{}
		}
	}
	yearPrev2 := cfg.ReportYear - 2
	yearPrev1 := cfg.ReportYear - 1
	histPrev2, err := opendata.LoadHistoryByPID(cfg.HistoryCSVPrev2, cfg.DataURLForYear(yearPrev2), pids)
	if err != nil {
		return 0, 0, fmt.Errorf("history %d: %w", yearPrev2, err)
	}
	histPrev1, err := opendata.LoadHistoryByPID(cfg.HistoryCSVPrev1, cfg.DataURLForYear(yearPrev1), pids)
	if err != nil {
		return 0, 0, fmt.Errorf("history %d: %w", yearPrev1, err)
	}

	matchedPrev2, matchedPrev1 := 0, 0
	for i := range flagged {
		flagged[i].Val2026 = flagged[i].CurrentTotalValue
		pid := strings.TrimSpace(flagged[i].PID)
		if rec, ok := histPrev2[pid]; ok {
			flagged[i].Val2024 = rec.Total
			flagged[i].HasVal2024 = true
			flagged[i].Imp2024 = rec.Imp
			flagged[i].HasImp2024 = true
			flagged[i].Tax2024 = rec.Tax
			flagged[i].HasTax2024 = true
			matchedPrev2++
			if rec.Total > 0 {
				flagged[i].Change3YrPct = (flagged[i].CurrentTotalValue - rec.Total) / rec.Total * 100
				flagged[i].HasChange3Yr = true
			}
		}
		if rec, ok := histPrev1[pid]; ok {
			flagged[i].Val2025 = rec.Total
			flagged[i].HasVal2025 = true
			flagged[i].Imp2025 = rec.Imp
			flagged[i].HasImp2025 = true
			flagged[i].Tax2025 = rec.Tax
			flagged[i].HasTax2025 = true
			matchedPrev1++
		}
	}
	return matchedPrev2, matchedPrev1, nil
}

func tokenSource(cfg *config.Config, httpClient *http.Client) (sheets.TokenSource, error) {
	if len(cfg.ServiceAccountJSON) > 0 {
		return sheets.ServiceAccountSource(cfg.ServiceAccountJSON, httpClient)
	}
	return sheets.RefreshTokenSource(cfg.GoogleClientID, cfg.GoogleClientSecret, cfg.GoogleRefreshToken, cfg.OAuthTokenURL, httpClient), nil
}

func printSummary(out io.Writer, cfg *config.Config, summary screen.Summary) {
	fmt.Fprintf(out, "properties: %d\n", summary.Properties)
	fmt.Fprintf(out, "report_year: %d  tax_year: %d  parcel_join: %t  history: %t\n", cfg.ReportYear, cfg.TaxYear, cfg.EnableParcelJoin, cfg.EnableHistory)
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
	fmt.Fprintf(out, "flagged before filters: %d\n", summary.FlaggedBeforeFilters)
	fmt.Fprintf(out, "excluded new_construction: %d\n", summary.ExcludedNewConstruction)
	fmt.Fprintf(out, "excluded min_assessed_value: %d\n", summary.ExcludedMinAssessedValue)
	fmt.Fprintf(out, "excluded min_est_savings: %d\n", summary.ExcludedMinEstSavings)
	fmt.Fprintf(out, "flagged properties: %d\n", summary.FlaggedCount)
	if cfg.EnableHistory {
		fmt.Fprintf(out, "history matched %d: %d  %d: %d\n", cfg.ReportYear-2, summary.HistoryMatched2024, cfg.ReportYear-1, summary.HistoryMatched2025)
	}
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
