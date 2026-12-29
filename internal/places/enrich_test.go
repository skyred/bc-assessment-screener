package places

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/skyred/bc-assessment-screener/internal/classify"
	"github.com/skyred/bc-assessment-screener/internal/screen"
)

func TestEnrichSkipsWhenAPIKeyUnset(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		http.Error(w, "should not be called", http.StatusInternalServerError)
	}))
	defer srv.Close()

	rows := []screen.Row{
		{PID: "C6", Folio: "F6", InferredClass: classify.Class6, Address: "400 COMMERCIAL DR V5L 3A3", EstYear1TaxSavings: 9000},
	}
	var buf bytes.Buffer
	stats, err := Enrich(rows, EnrichOptions{
		APIKey: "",
		Limit:  500,
		Client: NewClient(srv.Client(), srv.URL, "unused"),
		Out:    &buf,
	})
	if err != nil {
		t.Fatal(err)
	}
	if hits != 0 || stats.APICalls != 0 || stats.Enabled {
		t.Fatalf("expected skip, hits=%d stats=%+v", hits, stats)
	}
	if rows[0].BusinessName != "" || rows[0].Phone != "" {
		t.Fatalf("columns should stay blank: %+v", rows[0])
	}
	if !strings.Contains(buf.String(), "GOOGLE_PLACES_API_KEY unset") {
		t.Fatalf("missing skip log: %s", buf.String())
	}
}

func TestEnrichSkipsClass1AndSortsBySavings(t *testing.T) {
	var mu sync.Mutex
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Goog-FieldMask") != FieldMask {
			t.Errorf("bad field mask %q", r.Header.Get("X-Goog-FieldMask"))
		}
		var body searchRequest
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		queries = append(queries, body.TextQuery)
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"places": []map[string]any{{
				"displayName": map[string]string{"text": body.TextQuery},
				"primaryType": "store",
			}},
		})
	}))
	defer srv.Close()

	rows := []screen.Row{
		{PID: "R1", Folio: "FR1", InferredClass: classify.Class1, Address: "200 OAK ST V6H 1A1", EstYear1TaxSavings: 50_000},
		{PID: "C6-LOW", Folio: "F1", InferredClass: classify.Class6, Address: "100 LOW ST V5L 1A1", EstYear1TaxSavings: 800},
		{PID: "UNK", Folio: "FU", InferredClass: classify.Unknown, Address: "1 UNKNOWN ST", EstYear1TaxSavings: 40_000},
		{PID: "C5", Folio: "F5", InferredClass: classify.Class5, Address: "300 INDUSTRIAL AVE V5V 2A2", EstYear1TaxSavings: 2_000},
		{PID: "SPLIT", Folio: "FS", InferredClass: classify.SplitClass, Address: "500 MIXED ST V5K 4A4", EstYear1TaxSavings: 1_500},
		{PID: "C6-HIGH", Folio: "F2", InferredClass: classify.Class6, Address: "900 HIGH ST V5L 1A1", EstYear1TaxSavings: 9_000},
	}
	client := NewClient(srv.Client(), srv.URL, "k")
	client.Sleep = func(time.Duration) {}
	stats, err := Enrich(rows, EnrichOptions{APIKey: "k", Limit: 10, Client: client, Cache: NewCache("", nil, DefaultTab, 10)})
	if err != nil {
		t.Fatal(err)
	}
	if stats.Eligible != 4 || stats.APICalls != 4 {
		t.Fatalf("stats %+v", stats)
	}
	if rows[0].BusinessName != "" || rows[2].BusinessName != "" {
		t.Fatalf("class 1/unknown should be skipped: %+v", rows)
	}
	wantOrder := []string{
		"900 HIGH ST V5L 1A1, Vancouver, BC, Canada",
		"300 INDUSTRIAL AVE V5V 2A2, Vancouver, BC, Canada",
		"500 MIXED ST V5K 4A4, Vancouver, BC, Canada",
		"100 LOW ST V5L 1A1, Vancouver, BC, Canada",
	}
	if len(queries) != len(wantOrder) {
		t.Fatalf("queries %v", queries)
	}
	for i, q := range wantOrder {
		if queries[i] != q {
			t.Fatalf("query[%d]=%q want %q (all=%v)", i, queries[i], q, queries)
		}
	}
}

func TestPlacesLimitCapsLiveCallsAndCacheHitsAreFree(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_ = json.NewEncoder(w).Encode(map[string]any{
			"places": []map[string]any{{"displayName": map[string]string{"text": "Biz"}}},
		})
	}))
	defer srv.Close()

	cachePath := filepath.Join(t.TempDir(), ".places-cache.json")
	cache := NewCache(cachePath, nil, DefaultTab, 1)
	if err := cache.Load(); err != nil {
		t.Fatal(err)
	}
	if err := cache.Put(Entry{PID: "CACHED", BusinessName: "Cached Biz", Status: StatusMatched}); err != nil {
		t.Fatal(err)
	}
	if err := cache.Flush(); err != nil {
		t.Fatal(err)
	}

	rows := []screen.Row{
		{PID: "CACHED", Folio: "FC", InferredClass: classify.Class6, Address: "1 CACHED ST", EstYear1TaxSavings: 9_000},
		{PID: "LIVE1", Folio: "F1", InferredClass: classify.Class6, Address: "2 LIVE ST", EstYear1TaxSavings: 8_000},
		{PID: "LIVE2", Folio: "F2", InferredClass: classify.Class5, Address: "3 LIVE ST", EstYear1TaxSavings: 7_000},
		{PID: "LIVE3", Folio: "F3", InferredClass: classify.SplitClass, Address: "4 LIVE ST", EstYear1TaxSavings: 6_000},
	}
	client := NewClient(srv.Client(), srv.URL, "k")
	client.Sleep = func(time.Duration) {}
	var buf bytes.Buffer
	stats, err := Enrich(rows, EnrichOptions{
		APIKey: "k",
		Limit:  1,
		Client: client,
		Cache:  NewCache(cachePath, nil, DefaultTab, 10),
		Out:    &buf,
	})
	if err != nil {
		t.Fatal(err)
	}
	if stats.CacheHits != 1 || stats.APICalls != 1 || stats.SkippedCap != 2 || hits != 1 {
		t.Fatalf("stats %+v hits=%d log=%s", stats, hits, buf.String())
	}
	if rows[0].BusinessName != "Cached Biz" {
		t.Fatalf("cache hit not applied: %+v", rows[0])
	}
	if rows[1].BusinessName != "Biz" {
		t.Fatalf("live lookup not applied: %+v", rows[1])
	}
	if rows[2].BusinessName != "" || rows[3].BusinessName != "" {
		t.Fatalf("rows beyond limit should stay blank: %+v", rows)
	}
	if !strings.Contains(buf.String(), "enrichment cache hits: 1") || !strings.Contains(buf.String(), "places live API calls: 1") {
		t.Fatalf("missing summary: %s", buf.String())
	}
}

func TestLocalCacheResumeSkipsNegativeLookups(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_, _ = w.Write([]byte(`{"places":[]}`))
	}))
	defer srv.Close()

	cachePath := filepath.Join(t.TempDir(), ".places-cache.json")
	rows := []screen.Row{
		{PID: "NONE", Folio: "FN", InferredClass: classify.Class6, Address: "10 EMPTY ST V5L 1A1", EstYear1TaxSavings: 1_200},
	}
	client := NewClient(srv.Client(), srv.URL, "k")
	client.Sleep = func(time.Duration) {}

	first, err := Enrich(append([]screen.Row(nil), rows...), EnrichOptions{
		APIKey: "k", Limit: 5, Client: client, Cache: NewCache(cachePath, nil, DefaultTab, 1),
	})
	if err != nil {
		t.Fatal(err)
	}
	if first.APICalls != 1 || hits != 1 {
		t.Fatalf("first run %+v hits=%d", first, hits)
	}
	data, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"status": "empty"`) {
		t.Fatalf("negative lookup not cached: %s", data)
	}

	secondRows := append([]screen.Row(nil), rows...)
	second, err := Enrich(secondRows, EnrichOptions{
		APIKey: "k", Limit: 5, Client: client, Cache: NewCache(cachePath, nil, DefaultTab, 1),
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.APICalls != 0 || second.CacheHits != 1 || hits != 1 {
		t.Fatalf("resume rerun %+v hits=%d", second, hits)
	}
}

func TestZeroLimitDisablesLiveCalls(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
	}))
	defer srv.Close()
	rows := []screen.Row{
		{PID: "C6", Folio: "F6", InferredClass: classify.Class6, Address: "400 COMMERCIAL DR", EstYear1TaxSavings: 900},
	}
	stats, err := Enrich(rows, EnrichOptions{
		APIKey: "k",
		Limit:  0,
		Client: NewClient(srv.Client(), srv.URL, "k"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if hits != 0 || stats.APICalls != 0 || stats.SkippedCap != 1 {
		t.Fatalf("stats %+v hits=%d", stats, hits)
	}
}
