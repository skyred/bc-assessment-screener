package places

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSearchTextUsesStrictEnterpriseFieldMask(t *testing.T) {
	var gotMask, gotKey, gotPath, gotMethod string
	var gotBody searchRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMask = r.Header.Get("X-Goog-FieldMask")
		gotKey = r.Header.Get("X-Goog-Api-Key")
		gotPath = r.URL.Path
		gotMethod = r.Method
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"places": []map[string]any{{
				"displayName":            map[string]string{"text": "Harbour Cafe"},
				"primaryType":            "cafe",
				"primaryTypeDisplayName": map[string]string{"text": "Cafe"},
				"nationalPhoneNumber":    "(604) 555-0100",
				"websiteUri":             "https://harbour.example",
			}},
		})
	}))
	defer srv.Close()

	client := NewClient(srv.Client(), srv.URL, "test-key")
	client.Sleep = func(time.Duration) {}
	res, calls, err := client.SearchText("1000 OUTLIER ST V5L 1A1, Vancouver, BC, Canada", 5)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("calls %d", calls)
	}
	if gotMethod != http.MethodPost || gotPath != SearchPath {
		t.Fatalf("request %s %s", gotMethod, gotPath)
	}
	if gotKey != "test-key" {
		t.Fatalf("api key header %q", gotKey)
	}
	if gotMask != FieldMask {
		t.Fatalf("field mask %q", gotMask)
	}
	if strings.Contains(gotMask, " ") {
		t.Fatalf("field mask must not contain spaces: %q", gotMask)
	}
	for _, banned := range []string{"rating", "reviews", "editorialSummary", "currentOpeningHours", "userRatingCount", "priceLevel", "*"} {
		if strings.Contains(gotMask, banned) {
			t.Fatalf("atmosphere/wildcard field %q present in mask %q", banned, gotMask)
		}
	}
	if gotBody.PageSize != 1 || !strings.Contains(gotBody.TextQuery, "Vancouver, BC, Canada") {
		t.Fatalf("body %+v", gotBody)
	}
	if res.BusinessName != "Harbour Cafe" || res.BusinessType != "Cafe" || res.Phone != "(604) 555-0100" || res.Website != "https://harbour.example" || !res.Matched {
		t.Fatalf("result %+v", res)
	}
}

func TestSearchTextEmptyMatchAndRetry(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		if n == 1 {
			w.Header().Set("Retry-After", "0")
			http.Error(w, "rate limited", http.StatusTooManyRequests)
			return
		}
		if n == 2 {
			http.Error(w, "unavailable", http.StatusBadGateway)
			return
		}
		_, _ = io.WriteString(w, `{}`)
	}))
	defer srv.Close()

	client := NewClient(srv.Client(), srv.URL, "test-key")
	client.Backoff = time.Millisecond
	client.Sleep = func(time.Duration) {}
	res, calls, err := client.SearchText("EMPTY ST, Vancouver, BC, Canada", 5)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("expected 3 attempts, got %d", calls)
	}
	if res.Matched {
		t.Fatalf("expected empty match, got %+v", res)
	}
}

func TestSearchTextRespectsRemainingCallBudget(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Error(w, "rate limited", http.StatusTooManyRequests)
	}))
	defer srv.Close()

	client := NewClient(srv.Client(), srv.URL, "test-key")
	client.Backoff = time.Millisecond
	client.Sleep = func(time.Duration) {}
	_, calls, err := client.SearchText("LIMIT ST, Vancouver, BC, Canada", 1)
	if err == nil {
		t.Fatal("expected error after budget exhausted")
	}
	if calls != 1 || hits.Load() != 1 {
		t.Fatalf("calls=%d hits=%d", calls, hits.Load())
	}
}
