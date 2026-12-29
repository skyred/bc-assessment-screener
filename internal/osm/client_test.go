package osm

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLookupSendsIdentifyingUserAgent(t *testing.T) {
	var nomUA, ovUA string
	nom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nomUA = r.Header.Get("User-Agent")
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"lat": "49.2103658", "lon": "-123.0961962",
			"class": "shop", "type": "car",
			"address": map[string]string{"house_number": "400", "road": "Southeast Marine Drive"},
		}})
	}))
	defer nom.Close()
	ov := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ovUA = r.Header.Get("User-Agent")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"elements": []map[string]any{{
				"type": "node", "lat": 49.2103658, "lon": -123.0961962,
				"tags": map[string]string{"name": "Dueck on Marine", "shop": "car", "website": "https://www.dueckonmarine.com/", "addr:housenumber": "400", "addr:street": "Southeast Marine Drive"},
			}},
		})
	}))
	defer ov.Close()

	ua := DefaultUserAgent("dev@example.test")
	client := NewClient(nom.Client(), nom.URL, ov.URL, ua)
	client.NominatimMinInterval = 0
	client.OverpassMinInterval = 0
	client.Sleep = func(time.Duration) {}
	res, err := client.Lookup("400 MARINE DR SE V5X 4X2")
	if err != nil {
		t.Fatal(err)
	}
	if nomUA != ua || ovUA != ua {
		t.Fatalf("user-agent nominatim=%q overpass=%q want %q", nomUA, ovUA, ua)
	}
	if !strings.Contains(ua, "bc-assessment-screener") || !strings.Contains(ua, "github.com/skyred/bc-assessment-screener") || !strings.Contains(ua, "dev@example.test") {
		t.Fatalf("default user-agent missing identity: %q", ua)
	}
	if !res.Matched || res.BusinessName != "Dueck on Marine" || res.BusinessType != "shop=car" || res.Website != "https://www.dueckonmarine.com/" {
		t.Fatalf("result %+v", res)
	}
}

func TestNominatimThrottlesToOneRequestPerSecond(t *testing.T) {
	var hits atomic.Int32
	nom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"lat": "49.27", "lon": "-123.11",
			"class": "place", "type": "house",
			"address": map[string]string{"house_number": "100", "road": "Main Street"},
		}})
	}))
	defer nom.Close()
	ov := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"elements":[]}`)
	}))
	defer ov.Close()

	now := time.Unix(1_700_000_000, 0)
	var mu sync.Mutex
	var sleeps []time.Duration
	client := NewClient(nom.Client(), nom.URL, ov.URL, DefaultUserAgent(""))
	client.OverpassMinInterval = 0
	client.Now = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	client.Sleep = func(d time.Duration) {
		mu.Lock()
		sleeps = append(sleeps, d)
		now = now.Add(d)
		mu.Unlock()
	}

	if _, err := client.Lookup("100 MAIN ST"); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Lookup("200 MAIN ST"); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 2 {
		t.Fatalf("nominatim hits %d", hits.Load())
	}
	var waited time.Duration
	for _, d := range sleeps {
		waited += d
	}
	if waited < time.Second {
		t.Fatalf("expected >=1s nominatim throttle, slept %v (%v)", waited, sleeps)
	}
}

func TestLookupRetriesOn429(t *testing.T) {
	var nomHits, ovHits atomic.Int32
	nom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := nomHits.Add(1)
		if n == 1 {
			w.Header().Set("Retry-After", "0")
			http.Error(w, "slow down", http.StatusTooManyRequests)
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"lat": "49.2756315", "lon": "-123.1134717",
			"class": "place", "type": "house",
			"address": map[string]string{"house_number": "39", "road": "Smithe Street"},
		}})
	}))
	defer nom.Close()
	ov := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := ovHits.Add(1)
		if n == 1 {
			http.Error(w, "unavailable", http.StatusBadGateway)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"elements": []map[string]any{{
				"type":   "way",
				"center": map[string]float64{"lat": 49.2756315, "lon": -123.1134717},
				"tags":   map[string]string{"name": "Parq Vancouver", "amenity": "casino", "contact:phone": "604-555-0100", "contact:website": "https://parq.example"},
			}},
		})
	}))
	defer ov.Close()

	client := NewClient(nom.Client(), nom.URL, ov.URL, DefaultUserAgent(""))
	client.NominatimMinInterval = 0
	client.OverpassMinInterval = 0
	client.Backoff = time.Millisecond
	client.Sleep = func(time.Duration) {}
	res, err := client.Lookup("39 SMITHE ST V6B 0R3")
	if err != nil {
		t.Fatal(err)
	}
	if nomHits.Load() != 2 || ovHits.Load() != 2 {
		t.Fatalf("retries nominatim=%d overpass=%d", nomHits.Load(), ovHits.Load())
	}
	if !res.Matched || res.Phone != "604-555-0100" || res.Website != "https://parq.example" || res.BusinessType != "amenity=casino" {
		t.Fatalf("fallback tags %+v", res)
	}
}

func TestPickPOIPrefersAddressMatchOverNearest(t *testing.T) {
	lat, lon := 49.2756227, -123.1097479
	elements := []overpassElement{
		{Lat: 49.27580, Lon: -123.10990, Tags: map[string]string{"name": "enso Event Centre", "amenity": "nightclub", "addr:housenumber": "750", "addr:street": "Plaza of Nations"}},
		{Lat: 49.2754557, Lon: -123.1102450, Tags: map[string]string{"name": "Allan McGavin Sports Medicine Clinic", "amenity": "clinic", "phone": "+1-604-642-6761", "addr:housenumber": "750", "addr:street": "Pacific Boulevard"}},
		{Lat: 49.2765, Lon: -123.1110, Tags: map[string]string{"name": "Rogers Arena West Lot", "amenity": "parking"}},
	}
	best, ok := pickPOI(elements, lat, lon, 50, "750", "Pacific Boulevard")
	if !ok {
		t.Fatal("expected match")
	}
	if best.Tags["name"] != "Allan McGavin Sports Medicine Clinic" {
		t.Fatalf("picked %+v", best.Tags)
	}
}

func TestPhoneWebsitePreferPrimaryTags(t *testing.T) {
	got := resultFromTags(map[string]string{
		"name": "Cafe", "amenity": "cafe",
		"phone": "604-111-1111", "contact:phone": "604-222-2222",
		"website": "https://primary.example", "contact:website": "https://contact.example",
	})
	if got.Phone != "604-111-1111" || got.Website != "https://primary.example" {
		t.Fatalf("%+v", got)
	}
}
