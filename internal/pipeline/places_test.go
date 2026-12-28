package pipeline

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/skyred/bc-assessment-screener/internal/config"
	"github.com/skyred/bc-assessment-screener/internal/places"
	"github.com/skyred/bc-assessment-screener/internal/sheets"
)

func TestDryRunWithoutPlacesKeyLeavesColumnsBlank(t *testing.T) {
	exportPath := filepath.Join(t.TempDir(), "flagged.csv")
	cfg := samplePipelineConfig()
	cfg.ExportCSV = exportPath
	var buf bytes.Buffer
	res, err := Run(cfg, Options{Out: &buf})
	if err != nil {
		t.Fatal(err)
	}
	if res.Places.APICalls != 0 || res.Places.Enabled {
		t.Fatalf("places should be skipped: %+v", res.Places)
	}
	if !strings.Contains(buf.String(), "GOOGLE_PLACES_API_KEY unset") {
		t.Fatalf("missing skip log: %s", buf.String())
	}
	header := res.Flagged
	if len(header) == 0 {
		t.Fatal("expected flagged rows")
	}
	for _, row := range res.Flagged {
		if row.BusinessName != "" || row.BusinessType != "" || row.Phone != "" || row.Website != "" {
			t.Fatalf("enrichment columns should be blank: %+v", row)
		}
	}
}

func TestPlacesLocalCacheResumeOnDryRun(t *testing.T) {
	placesMock := newPlacesMock()
	srv := httptest.NewServer(placesMock)
	defer srv.Close()

	cachePath := filepath.Join(t.TempDir(), ".places-cache.json")
	cfg := samplePipelineConfig()
	cfg.GooglePlacesAPIKey = "test-key"
	cfg.PlacesLimit = 50
	cfg.PlacesCacheFile = cachePath
	cfg.PlacesBaseURL = srv.URL
	client := places.NewClient(srv.Client(), srv.URL, "test-key")

	first, err := Run(cfg, Options{Out: ioDiscard(), Places: client})
	if err != nil {
		t.Fatal(err)
	}
	if first.Places.APICalls == 0 {
		t.Fatalf("expected live calls, stats=%+v flagged=%d", first.Places, len(first.Flagged))
	}
	firstCalls := placesMock.calls()

	second, err := Run(cfg, Options{Out: ioDiscard(), Places: client})
	if err != nil {
		t.Fatal(err)
	}
	if second.Places.APICalls != 0 || second.Places.CacheHits == 0 {
		t.Fatalf("resume should use cache: %+v", second.Places)
	}
	if placesMock.calls() != firstCalls {
		t.Fatalf("resume burned extra quota: before=%d after=%d", firstCalls, placesMock.calls())
	}
}

func TestPlacesSheetsCacheSurvivesFullRerun(t *testing.T) {
	placesMock := newPlacesMock()
	placesSrv := httptest.NewServer(placesMock)
	defer placesSrv.Close()

	sheetMock := newPipelineSheets()
	sheetSrv := httptest.NewServer(sheetMock)
	defer sheetSrv.Close()

	cfg := samplePipelineConfig()
	cfg.DryRun = false
	cfg.GoogleSheetID = "sheet-123"
	cfg.GooglePlacesAPIKey = "test-key"
	cfg.PlacesLimit = 50
	cfg.PlacesBaseURL = placesSrv.URL
	cfg.ResultsTab = "Flagged Properties"
	cfg.CheckpointTab = "_checkpoint"
	cfg.PlacesCacheTab = "_places_cache"
	cfg.BatchSize = 50

	sheetsClient := sheets.NewClient(sheetSrv.Client(), sheetSrv.URL, "sheet-123", sheets.StaticToken("tok"))
	placesClient := places.NewClient(placesSrv.Client(), placesSrv.URL, "test-key")

	first, err := Run(cfg, Options{Out: ioDiscard(), Sheets: sheetsClient, Places: placesClient})
	if err != nil {
		t.Fatal(err)
	}
	if first.Places.APICalls == 0 {
		t.Fatalf("expected live places calls: %+v", first.Places)
	}
	if got := sheetMock.dataRows("_places_cache"); len(got) == 0 {
		t.Fatal("expected _places_cache rows after first run")
	}
	firstCalls := placesMock.calls()

	cfg.FullRerun = true
	second, err := Run(cfg, Options{Out: ioDiscard(), Sheets: sheetsClient, Places: placesClient})
	if err != nil {
		t.Fatal(err)
	}
	if second.Places.APICalls != 0 || second.Places.CacheHits == 0 {
		t.Fatalf("full rerun should reuse _places_cache: %+v", second.Places)
	}
	if placesMock.calls() != firstCalls {
		t.Fatalf("full rerun burned extra places quota: before=%d after=%d", firstCalls, placesMock.calls())
	}
	if got := sheetMock.dataRows("_places_cache"); len(got) == 0 {
		t.Fatal("_places_cache was cleared by full rerun")
	}

	results := sheetMock.values("Flagged Properties")
	if len(results) == 0 {
		t.Fatal("missing results header")
	}
	header := strings.Join(results[0], ",")
	for _, col := range []string{"Business Name", "Business Type", "Phone", "Website"} {
		if !strings.Contains(header, col) {
			t.Fatalf("missing column %s in %v", col, results[0])
		}
	}
}

func samplePipelineConfig() *config.Config {
	return &config.Config{
		ReportYear:               2026,
		TaxYear:                  2027,
		CSVPath:                  filepath.Join("..", "..", "testdata", "property-tax-report-sample.csv"),
		DryRun:                   true,
		BatchSize:                300,
		YoYExcessThresholdPct:    5,
		EquityGapThresholdPct:    25,
		MinPeerGroupSize:         3,
		HighValueClass1Threshold: 4_000_000,
		MillRateClass1:           3.36394,
		MillRateClass5:           12.36672,
		MillRateClass6:           12.46720,
		ASTThresholdLow:          3_000_000,
		ASTThresholdHigh:         4_000_000,
		ASTRateLow:               0.003,
		ASTRateHigh:              0.006,
		InferASTRateLow:          0.002,
		InferASTRateHigh:         0.004,
		LandUtilityAllowance:     12_000,
		StrataUtilityAllowance:   4_000,
		ClassMatchRelTol:         0.03,
		ClassMatchAbsTol:         75,
		NewConstructionFilter:    "off",
		PlacesLimit:              500,
		PlacesCacheTab:           "_places_cache",
	}
}

func ioDiscard() *bytes.Buffer { return &bytes.Buffer{} }

type placesMock struct {
	mu    sync.Mutex
	n     int
	masks []string
}

func newPlacesMock() *placesMock { return &placesMock{} }

func (m *placesMock) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	m.n++
	m.masks = append(m.masks, r.Header.Get("X-Goog-FieldMask"))
	m.mu.Unlock()
	if r.Header.Get("X-Goog-FieldMask") != places.FieldMask {
		http.Error(w, "bad field mask", http.StatusBadRequest)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"places": []map[string]any{{
			"displayName":            map[string]string{"text": "Sample Biz"},
			"primaryTypeDisplayName": map[string]string{"text": "Store"},
			"nationalPhoneNumber":    "604-555-0199",
			"websiteUri":             "https://example.test",
		}},
	})
}

func (m *placesMock) calls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.n
}

type pipelineSheets struct {
	mu     sync.Mutex
	sheets map[string][][]string
	ids    map[string]int
	nextID int
}

func newPipelineSheets() *pipelineSheets {
	return &pipelineSheets{sheets: map[string][][]string{}, ids: map[string]int{}, nextID: 1}
}

func (m *pipelineSheets) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	path := r.URL.Path
	switch {
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/v4/spreadsheets/") && !strings.Contains(path, "/values/"):
		m.writeSpreadsheet(w)
	case r.Method == http.MethodPost && strings.HasSuffix(path, ":batchUpdate"):
		m.handleBatchUpdate(w, r)
	case r.Method == http.MethodGet && strings.Contains(path, "/values/"):
		title := pipelineSheetFromPath(r.URL.Path)
		_ = json.NewEncoder(w).Encode(map[string]any{"values": m.sheets[title]})
	case r.Method == http.MethodPut && strings.Contains(path, "/values/"):
		title := pipelineSheetFromPath(r.URL.Path)
		var vr struct {
			Values [][]string `json:"values"`
		}
		_ = json.NewDecoder(r.Body).Decode(&vr)
		m.ensure(title)
		m.sheets[title] = append([][]string(nil), vr.Values...)
		_ = json.NewEncoder(w).Encode(map[string]any{"updatedRows": len(vr.Values)})
	case r.Method == http.MethodPost && strings.HasSuffix(path, ":append"):
		title := pipelineSheetFromPath(strings.TrimSuffix(r.URL.Path, ":append"))
		var vr struct {
			Values [][]string `json:"values"`
		}
		_ = json.NewDecoder(r.Body).Decode(&vr)
		m.ensure(title)
		m.sheets[title] = append(m.sheets[title], vr.Values...)
		_ = json.NewEncoder(w).Encode(map[string]any{"updates": map[string]any{"updatedRows": len(vr.Values)}})
	case r.Method == http.MethodPost && strings.HasSuffix(path, ":clear"):
		title := pipelineSheetFromPath(strings.TrimSuffix(r.URL.Path, ":clear"))
		m.ensure(title)
		m.sheets[title] = nil
		_ = json.NewEncoder(w).Encode(map[string]any{"clearedRange": title})
	default:
		http.Error(w, "unhandled "+r.Method+" "+path, http.StatusNotFound)
	}
}

func (m *pipelineSheets) writeSpreadsheet(w http.ResponseWriter) {
	type prop struct {
		SheetID int    `json:"sheetId"`
		Title   string `json:"title"`
	}
	type sheet struct {
		Properties prop `json:"properties"`
	}
	out := struct {
		Sheets []sheet `json:"sheets"`
	}{}
	for title, id := range m.ids {
		out.Sheets = append(out.Sheets, sheet{Properties: prop{SheetID: id, Title: title}})
	}
	_ = json.NewEncoder(w).Encode(out)
}

func (m *pipelineSheets) handleBatchUpdate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Requests []struct {
			AddSheet *struct {
				Properties struct {
					Title string `json:"title"`
				} `json:"properties"`
			} `json:"addSheet"`
		} `json:"requests"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	for _, req := range body.Requests {
		if req.AddSheet == nil {
			continue
		}
		title := req.AddSheet.Properties.Title
		if _, ok := m.ids[title]; !ok {
			m.ids[title] = m.nextID
			m.nextID++
			m.sheets[title] = nil
		}
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{}`))
}

func (m *pipelineSheets) ensure(title string) {
	if _, ok := m.ids[title]; !ok {
		m.ids[title] = m.nextID
		m.nextID++
	}
}

func (m *pipelineSheets) dataRows(title string) [][]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	vals := m.sheets[title]
	if len(vals) <= 1 {
		return nil
	}
	out := make([][]string, len(vals)-1)
	copy(out, vals[1:])
	return out
}

func (m *pipelineSheets) values(title string) [][]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([][]string(nil), m.sheets[title]...)
}

func pipelineSheetFromPath(path string) string {
	_, rest, ok := strings.Cut(path, "/values/")
	if !ok {
		return ""
	}
	rest, _ = url.PathUnescape(rest)
	rest = strings.TrimSuffix(rest, ":append")
	rest = strings.TrimSuffix(rest, ":clear")
	if i := strings.Index(rest, "!"); i >= 0 {
		rest = rest[:i]
	}
	return strings.Trim(rest, "'")
}
