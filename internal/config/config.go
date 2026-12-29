package config

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	ReportYear                  int
	TaxYear                     int
	CSVPath                     string
	DataURL                     string
	ParcelCSVPath               string
	ParcelDataURL               string
	EnableParcelJoin            bool
	EnableHistory               bool
	FullRerun                   bool
	DryRun                      bool
	ExportCSV                   string
	BatchSize                   int
	MinEstSavings               float64
	MinAssessedValue            float64
	NewConstructionFilter       string
	NewConstructionImpRatio     float64
	NewConstructionBlankYBRatio float64
	NewConstructionLowPrevImp   float64
	NewConstructionImpShare     float64
	NewConstructionRecentYears  int
	HistoryCSVPrev2             string
	HistoryCSVPrev1             string
	YoYExcessThresholdPct       float64
	EquityGapThresholdPct       float64
	MinPeerGroupSize            int
	HighValueClass1Threshold    float64
	MillRateClass1              float64
	MillRateClass5              float64
	MillRateClass6              float64
	ASTThresholdLow             float64
	ASTThresholdHigh            float64
	ASTRateLow                  float64
	ASTRateHigh                 float64
	InferASTRateLow             float64
	InferASTRateHigh            float64
	LandUtilityAllowance        float64
	StrataUtilityAllowance      float64
	ClassMatchRelTol            float64
	ClassMatchAbsTol            float64
	GoogleSheetID               string
	ResultsTab                  string
	CheckpointTab               string
	ServiceAccountJSON          []byte
	GoogleClientID              string
	GoogleClientSecret          string
	GoogleRefreshToken          string
	SheetsBaseURL               string
	OAuthTokenURL               string
	GooglePlacesAPIKey          string
	PlacesLimit                 int
	PlacesCacheFile             string
	PlacesCacheTab              string
	PlacesBaseURL               string
	EnableOSM                   bool
	OSMLimit                    int
	OSMUserAgent                string
	OSMContactEmail             string
	NominatimURL                string
	OverpassURL                 string
}

type millRates struct {
	Class1 float64
	Class5 float64
	Class6 float64
}

var millRatesByYear = map[int]millRates{
	2025: {Class1: 3.11827, Class5: 11.02684, Class6: 11.13426},
	2026: {Class1: 3.36394, Class5: 12.36672, Class6: 12.46720},
}

type astRates struct {
	Low  float64
	High float64
}

func astRatesForYear(year int) astRates {
	if year >= 2027 {
		return astRates{Low: 0.003, High: 0.006}
	}
	return astRates{Low: 0.002, High: 0.004}
}

func Load(args Args) (*Config, error) {
	if err := loadDotEnv(".env"); err != nil {
		return nil, err
	}

	reportYear := envInt("REPORT_YEAR", 2026)
	if args.ReportYear > 0 {
		reportYear = args.ReportYear
	}
	taxYear := envInt("TAX_YEAR", 2027)

	mills, ok := millRatesByYear[reportYear]
	if !ok {
		mills = millRatesByYear[2026]
	}

	inferAST := astRatesForYear(reportYear)
	saveAST := astRatesForYear(taxYear)

	cfg := &Config{
		ReportYear:                  reportYear,
		TaxYear:                     taxYear,
		CSVPath:                     firstNonEmpty(args.CSVPath, os.Getenv("CSV_PATH")),
		DataURL:                     envString("DATA_URL", "https://opendata.vancouver.ca/api/explore/v2.1/catalog/datasets/property-tax-report/exports/csv?where=report_year%3D%27{year}%27"),
		ParcelCSVPath:               firstNonEmpty(args.ParcelCSVPath, os.Getenv("PARCEL_CSV_PATH")),
		ParcelDataURL:               envString("PARCEL_DATA_URL", "https://opendata.vancouver.ca/api/explore/v2.1/catalog/datasets/property-parcel-polygons/exports/csv"),
		EnableParcelJoin:            args.WithParcels || envBool("ENABLE_PARCEL_JOIN", false),
		EnableHistory:               !args.NoHistory && envBool("ENABLE_HISTORY", true),
		FullRerun:                   args.FullRerun || envBool("FULL_RERUN", false),
		DryRun:                      args.DryRun || envBool("DRY_RUN", false),
		ExportCSV:                   firstNonEmpty(args.ExportCSV, os.Getenv("EXPORT_CSV")),
		BatchSize:                   envInt("BATCH_SIZE", 300),
		MinEstSavings:               envFloat("MIN_EST_SAVINGS", 500),
		MinAssessedValue:            envFloat("MIN_ASSESSED_VALUE", 50_000),
		NewConstructionFilter:       strings.ToLower(envString("NEW_CONSTRUCTION_FILTER", "exclude")),
		NewConstructionImpRatio:     envFloat("NEW_CONSTRUCTION_IMP_RATIO", 2.0),
		NewConstructionBlankYBRatio: envFloat("NEW_CONSTRUCTION_BLANK_YB_RATIO", 1.5),
		NewConstructionLowPrevImp:   envFloat("NEW_CONSTRUCTION_LOW_PREV_IMP", 100_000),
		NewConstructionImpShare:     envFloat("NEW_CONSTRUCTION_IMP_SHARE", 0.60),
		NewConstructionRecentYears:  envInt("NEW_CONSTRUCTION_RECENT_YEARS", 3),
		HistoryCSVPrev2:             firstNonEmpty(os.Getenv(fmt.Sprintf("HISTORY_CSV_%d", reportYear-2)), os.Getenv("HISTORY_CSV_PREV2")),
		HistoryCSVPrev1:             firstNonEmpty(os.Getenv(fmt.Sprintf("HISTORY_CSV_%d", reportYear-1)), os.Getenv("HISTORY_CSV_PREV1")),
		YoYExcessThresholdPct:       envFloat("YOY_EXCESS_THRESHOLD_PCT", 5),
		EquityGapThresholdPct:       envFloat("EQUITY_GAP_THRESHOLD_PCT", 25),
		MinPeerGroupSize:            envInt("MIN_PEER_GROUP_SIZE", 8),
		HighValueClass1Threshold:    envFloat("HIGH_VALUE_CLASS1_THRESHOLD", 4_000_000),
		MillRateClass1:              envFloat("MILL_RATE_CLASS1", mills.Class1),
		MillRateClass5:              envFloat("MILL_RATE_CLASS5", mills.Class5),
		MillRateClass6:              envFloat("MILL_RATE_CLASS6", mills.Class6),
		ASTThresholdLow:             envFloat("AST_THRESHOLD_LOW", 3_000_000),
		ASTThresholdHigh:            envFloat("AST_THRESHOLD_HIGH", 4_000_000),
		ASTRateLow:                  envFloat("AST_RATE_LOW", saveAST.Low),
		ASTRateHigh:                 envFloat("AST_RATE_HIGH", saveAST.High),
		InferASTRateLow:             envFloat("INFER_AST_RATE_LOW", inferAST.Low),
		InferASTRateHigh:            envFloat("INFER_AST_RATE_HIGH", inferAST.High),
		LandUtilityAllowance:        envFloat("LAND_UTILITY_ALLOWANCE", 12_000),
		StrataUtilityAllowance:      envFloat("STRATA_UTILITY_ALLOWANCE", 4_000),
		ClassMatchRelTol:            envFloat("CLASS_MATCH_REL_TOL", 0.03),
		ClassMatchAbsTol:            envFloat("CLASS_MATCH_ABS_TOL", 75),
		GoogleSheetID:               os.Getenv("GOOGLE_SHEET_ID"),
		ResultsTab:                  envString("RESULTS_TAB", "Flagged Properties"),
		CheckpointTab:               envString("CHECKPOINT_TAB", "_checkpoint"),
		GoogleClientID:              os.Getenv("GOOGLE_CLIENT_ID"),
		GoogleClientSecret:          os.Getenv("GOOGLE_CLIENT_SECRET"),
		GoogleRefreshToken:          os.Getenv("GOOGLE_REFRESH_TOKEN"),
		SheetsBaseURL:               envString("SHEETS_BASE_URL", "https://sheets.googleapis.com"),
		OAuthTokenURL:               envString("GOOGLE_OAUTH_TOKEN_URL", "https://oauth2.googleapis.com/token"),
		GooglePlacesAPIKey:          strings.TrimSpace(os.Getenv("GOOGLE_PLACES_API_KEY")),
		PlacesLimit:                 envInt("PLACES_LIMIT", 500),
		PlacesCacheFile:             firstNonEmpty(args.PlacesCache, os.Getenv("PLACES_CACHE_FILE")),
		PlacesCacheTab:              envString("PLACES_CACHE_TAB", "_places_cache"),
		PlacesBaseURL:               envString("PLACES_BASE_URL", "https://places.googleapis.com"),
		EnableOSM:                   !args.NoOSM && envBool("ENABLE_OSM", true),
		OSMLimit:                    envInt("OSM_LIMIT", 50),
		OSMUserAgent:                strings.TrimSpace(os.Getenv("OSM_USER_AGENT")),
		OSMContactEmail:             strings.TrimSpace(os.Getenv("OSM_CONTACT_EMAIL")),
		NominatimURL:                envString("NOMINATIM_URL", "https://nominatim.openstreetmap.org"),
		OverpassURL:                 envString("OVERPASS_URL", "https://overpass-api.de/api/interpreter"),
	}

	if args.BatchSize > 0 {
		cfg.BatchSize = args.BatchSize
	}
	if cfg.BatchSize < 1 {
		return nil, fmt.Errorf("BATCH_SIZE must be >= 1")
	}
	if args.MinEstSavings != nil {
		cfg.MinEstSavings = *args.MinEstSavings
	}
	if args.MinAssessedValue != nil {
		cfg.MinAssessedValue = *args.MinAssessedValue
	}
	if args.PlacesLimit != nil {
		cfg.PlacesLimit = *args.PlacesLimit
	}
	if cfg.PlacesLimit < 0 {
		return nil, fmt.Errorf("PLACES_LIMIT must be >= 0")
	}
	if args.OSMLimit != nil {
		cfg.OSMLimit = *args.OSMLimit
	}
	if cfg.OSMLimit < 0 {
		return nil, fmt.Errorf("OSM_LIMIT must be >= 0")
	}
	if cfg.MinEstSavings < 0 {
		return nil, fmt.Errorf("MIN_EST_SAVINGS must be >= 0")
	}
	if cfg.MinAssessedValue < 0 {
		return nil, fmt.Errorf("MIN_ASSESSED_VALUE must be >= 0")
	}
	switch cfg.NewConstructionFilter {
	case "exclude", "tag", "include", "off":
	default:
		return nil, fmt.Errorf("NEW_CONSTRUCTION_FILTER must be exclude, tag, include, or off")
	}

	sa, err := loadServiceAccount(os.Getenv("GOOGLE_SERVICE_ACCOUNT_JSON"))
	if err != nil {
		return nil, err
	}
	cfg.ServiceAccountJSON = sa

	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *Config) Validate() error {
	var missing []string
	if c.ReportYear <= 0 {
		missing = append(missing, "REPORT_YEAR")
	}
	if c.DryRun {
		if len(missing) > 0 {
			return fmt.Errorf("missing required config: %s", strings.Join(missing, ", "))
		}
		return nil
	}
	if strings.TrimSpace(c.GoogleSheetID) == "" {
		missing = append(missing, "GOOGLE_SHEET_ID")
	}
	hasSA := len(c.ServiceAccountJSON) > 0
	hasOAuth := c.GoogleClientID != "" && c.GoogleClientSecret != "" && c.GoogleRefreshToken != ""
	if !hasSA && !hasOAuth {
		missing = append(missing, "GOOGLE_SERVICE_ACCOUNT_JSON or GOOGLE_CLIENT_ID/GOOGLE_CLIENT_SECRET/GOOGLE_REFRESH_TOKEN")
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required config: %s", strings.Join(missing, ", "))
	}
	return nil
}

func (c *Config) ResolvedDataURL() string {
	return c.DataURLForYear(c.ReportYear)
}

func (c *Config) DataURLForYear(year int) string {
	return strings.ReplaceAll(c.DataURL, "{year}", strconv.Itoa(year))
}

type Args struct {
	DryRun           bool
	FullRerun        bool
	WithParcels      bool
	CSVPath          string
	ParcelCSVPath    string
	ReportYear       int
	BatchSize        int
	NoHistory        bool
	ExportCSV        string
	MinEstSavings    *float64
	MinAssessedValue *float64
	PlacesLimit      *int
	PlacesCache      string
	NoOSM            bool
	OSMLimit         *int
}

func loadDotEnv(path string) error {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		if len(val) >= 2 {
			if (val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'') {
				val = val[1 : len(val)-1]
			}
		}
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		if err := os.Setenv(key, val); err != nil {
			return err
		}
	}
	return sc.Err()
}

func loadServiceAccount(raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	if strings.HasPrefix(raw, "{") {
		if !json.Valid([]byte(raw)) {
			return nil, fmt.Errorf("GOOGLE_SERVICE_ACCOUNT_JSON is not valid JSON")
		}
		return []byte(raw), nil
	}
	if decoded, err := base64.StdEncoding.DecodeString(raw); err == nil && json.Valid(decoded) {
		return decoded, nil
	}
	if decoded, err := base64.RawStdEncoding.DecodeString(raw); err == nil && json.Valid(decoded) {
		return decoded, nil
	}
	data, err := os.ReadFile(raw)
	if err != nil {
		return nil, fmt.Errorf("GOOGLE_SERVICE_ACCOUNT_JSON: %w", err)
	}
	if !json.Valid(data) {
		return nil, fmt.Errorf("GOOGLE_SERVICE_ACCOUNT_JSON file is not valid JSON")
	}
	return data, nil
}

func envString(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func envFloat(key string, fallback float64) float64 {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return fallback
	}
	return n
}

func envBool(key string, fallback bool) bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv(key)))
	if v == "" {
		return fallback
	}
	switch v {
	case "1", "true", "yes", "y", "on":
		return true
	case "0", "false", "no", "n", "off":
		return false
	default:
		return fallback
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
