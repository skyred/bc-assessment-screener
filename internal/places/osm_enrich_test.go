package places

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/skyred/bc-assessment-screener/internal/classify"
	"github.com/skyred/bc-assessment-screener/internal/osm"
	"github.com/skyred/bc-assessment-screener/internal/screen"
)

func TestOSMEnrichmentDefaultPathAndSourceColumn(t *testing.T) {
	osmClient, nom, ov := newOSMMock(t, osmFixture{
		name: "Dueck on Marine", shop: "car", website: "https://www.dueckonmarine.com/",
	})
	defer nom.Close()
	defer ov.Close()

	rows := []screen.Row{
		{PID: "C5", Folio: "F5", InferredClass: classify.Class5, Address: "400 MARINE DR SE V5X 4X2", EstYear1TaxSavings: 4000},
		{PID: "C1", Folio: "F1", InferredClass: classify.Class1, Address: "200 OAK ST", EstYear1TaxSavings: 9000},
	}
	stats, err := Enrich(rows, EnrichOptions{
		EnableOSM: true,
		OSMLimit:  10,
		OSM:       osmClient,
		Cache:     NewCache("", nil, DefaultTab, 10),
	})
	if err != nil {
		t.Fatal(err)
	}
	if stats.OSMCalls != 1 || stats.Matched != 1 || stats.APICalls != 0 {
		t.Fatalf("stats %+v", stats)
	}
	if rows[0].BusinessName != "Dueck on Marine" || rows[0].Source != SourceOSM || rows[0].Website == "" {
		t.Fatalf("osm row %+v", rows[0])
	}
	if rows[1].BusinessName != "" || rows[1].Source != "" {
		t.Fatalf("class 1 should stay blank: %+v", rows[1])
	}
}

func TestGoogleFirstThenOSMFallback(t *testing.T) {
	var googleHits atomic.Int32
	google := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		googleHits.Add(1)
		_, _ = io.WriteString(w, `{"places":[]}`)
	}))
	defer google.Close()

	osmClient, nom, ov := newOSMMock(t, osmFixture{
		name: "Parq Vancouver", amenity: "casino", phone: "604-555-0199",
	})
	defer nom.Close()
	defer ov.Close()

	rows := []screen.Row{
		{PID: "C6", Folio: "F6", InferredClass: classify.Class6, Address: "39 SMITHE ST V6B 0R3", EstYear1TaxSavings: 8000},
	}
	gclient := NewClient(google.Client(), google.URL, "k")
	gclient.Sleep = func(time.Duration) {}
	stats, err := Enrich(rows, EnrichOptions{
		APIKey:    "k",
		Limit:     5,
		Client:    gclient,
		EnableOSM: true,
		OSMLimit:  5,
		OSM:       osmClient,
		Cache:     NewCache("", nil, DefaultTab, 10),
	})
	if err != nil {
		t.Fatal(err)
	}
	if googleHits.Load() != 1 || stats.APICalls != 1 || stats.OSMCalls != 1 {
		t.Fatalf("expected google miss then osm fallback: hits=%d stats=%+v", googleHits.Load(), stats)
	}
	if rows[0].BusinessName != "Parq Vancouver" || rows[0].Source != SourceOSM || rows[0].Phone != "604-555-0199" {
		t.Fatalf("fallback row %+v", rows[0])
	}
}

func TestGoogleMatchSkipsOSM(t *testing.T) {
	google := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"places": []map[string]any{{
				"displayName":            map[string]string{"text": "Google Biz"},
				"primaryTypeDisplayName": map[string]string{"text": "Store"},
			}},
		})
	}))
	defer google.Close()

	var osmHits atomic.Int32
	nom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		osmHits.Add(1)
		http.Error(w, "osm should not run", http.StatusInternalServerError)
	}))
	defer nom.Close()
	ov := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		osmHits.Add(1)
	}))
	defer ov.Close()

	rows := []screen.Row{
		{PID: "C6", Folio: "F6", InferredClass: classify.Class6, Address: "100 MAIN ST", EstYear1TaxSavings: 1000},
	}
	gclient := NewClient(google.Client(), google.URL, "k")
	gclient.Sleep = func(time.Duration) {}
	osmClient := osm.NewClient(nom.Client(), nom.URL, ov.URL, osm.DefaultUserAgent(""))
	osmClient.NominatimMinInterval = 0
	osmClient.OverpassMinInterval = 0
	osmClient.Sleep = func(time.Duration) {}

	stats, err := Enrich(rows, EnrichOptions{
		APIKey: "k", Limit: 5, Client: gclient,
		EnableOSM: true, OSMLimit: 5, OSM: osmClient,
		Cache: NewCache("", nil, DefaultTab, 10),
	})
	if err != nil {
		t.Fatal(err)
	}
	if stats.APICalls != 1 || stats.OSMCalls != 0 || osmHits.Load() != 0 {
		t.Fatalf("google match should skip osm: stats=%+v osmHits=%d", stats, osmHits.Load())
	}
	if rows[0].Source != SourceGoogle || rows[0].BusinessName != "Google Biz" {
		t.Fatalf("google row %+v", rows[0])
	}
}

func TestOSMLimitCacheResumeAndSource(t *testing.T) {
	osmClient, nom, ov := newOSMMock(t, osmFixture{name: "Stemcell Technologies", office: "research"})
	defer nom.Close()
	defer ov.Close()

	cachePath := filepath.Join(t.TempDir(), ".places-cache.json")
	rows := []screen.Row{
		{PID: "LIVE1", Folio: "F1", InferredClass: classify.Class6, Address: "1618 STATION ST V6A 1B6", EstYear1TaxSavings: 9000},
		{PID: "LIVE2", Folio: "F2", InferredClass: classify.Class5, Address: "400 MARINE DR SE V5X 4X2", EstYear1TaxSavings: 8000},
	}
	var buf bytes.Buffer
	first, err := Enrich(append([]screen.Row(nil), rows...), EnrichOptions{
		EnableOSM: true, OSMLimit: 1, OSM: osmClient,
		Cache: NewCache(cachePath, nil, DefaultTab, 1), Out: &buf,
	})
	if err != nil {
		t.Fatal(err)
	}
	if first.OSMCalls != 1 || first.SkippedCap != 1 {
		t.Fatalf("limit stats %+v log=%s", first, buf.String())
	}

	data, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"source": "osm"`) {
		t.Fatalf("cache missing source: %s", data)
	}

	secondRows := append([]screen.Row(nil), rows...)
	second, err := Enrich(secondRows, EnrichOptions{
		EnableOSM: true, OSMLimit: 1, OSM: osmClient,
		Cache: NewCache(cachePath, nil, DefaultTab, 1),
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.CacheHits != 1 || second.OSMCalls != 1 || second.SkippedCap != 0 {
		t.Fatalf("resume stats %+v", second)
	}
	if secondRows[0].Source != SourceOSM || secondRows[0].BusinessName == "" {
		t.Fatalf("cached osm row %+v", secondRows[0])
	}
	if secondRows[1].Source != SourceOSM {
		t.Fatalf("second live row %+v", secondRows[1])
	}
}

type osmFixture struct {
	name    string
	shop    string
	office  string
	amenity string
	phone   string
	website string
}

func newOSMMock(t *testing.T, fix osmFixture) (*osm.Client, *httptest.Server, *httptest.Server) {
	t.Helper()
	nom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Errorf("missing nominatim user-agent")
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"lat": "49.2707165", "lon": "-123.0974495",
			"class": "place", "type": "house",
			"address": map[string]string{"house_number": "1", "road": "Main Street"},
		}})
	}))
	ov := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Errorf("missing overpass user-agent")
		}
		tags := map[string]string{"name": fix.name}
		if fix.shop != "" {
			tags["shop"] = fix.shop
		}
		if fix.office != "" {
			tags["office"] = fix.office
		}
		if fix.amenity != "" {
			tags["amenity"] = fix.amenity
		}
		if fix.phone != "" {
			tags["phone"] = fix.phone
		}
		if fix.website != "" {
			tags["website"] = fix.website
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"elements": []map[string]any{{
				"type": "node", "lat": 49.2707165, "lon": -123.0974495, "tags": tags,
			}},
		})
	}))
	client := osm.NewClient(nom.Client(), nom.URL, ov.URL, osm.DefaultUserAgent("test@example.test"))
	client.NominatimMinInterval = 0
	client.OverpassMinInterval = 0
	client.Sleep = func(time.Duration) {}
	return client, nom, ov
}
