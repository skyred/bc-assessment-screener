package places

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/skyred/bc-assessment-screener/internal/classify"
	"github.com/skyred/bc-assessment-screener/internal/osm"
	"github.com/skyred/bc-assessment-screener/internal/screen"
)

type Stats struct {
	Enabled     bool
	Eligible    int
	CacheHits   int
	APICalls    int
	OSMCalls    int
	Matched     int
	SkippedCap  int
	Errors      int
	GoogleFirst bool
}

type EnrichOptions struct {
	APIKey    string
	Limit     int
	Client    *Client
	Cache     *Cache
	Out       io.Writer
	EnableOSM bool
	OSMLimit  int
	OSM       *osm.Client
}

func EligibleClass(class string) bool {
	switch class {
	case classify.Class5, classify.Class6, classify.SplitClass:
		return true
	default:
		return false
	}
}

func Query(row screen.Row) string {
	addr := strings.TrimSpace(row.Address)
	if addr == "" {
		return ""
	}
	return addr + ", Vancouver, BC, Canada"
}

func CacheKey(row screen.Row) string {
	if pid := strings.TrimSpace(row.PID); pid != "" {
		return pid
	}
	if folio := strings.TrimSpace(row.Folio); folio != "" {
		return "folio:" + folio
	}
	return ""
}

func Enrich(rows []screen.Row, opt EnrichOptions) (Stats, error) {
	out := opt.Out
	if out == nil {
		out = io.Discard
	}
	stats := Stats{}
	googleOn := strings.TrimSpace(opt.APIKey) != ""
	osmOn := opt.EnableOSM
	if !googleOn && !osmOn {
		fmt.Fprintln(out, "business enrichment skipped: GOOGLE_PLACES_API_KEY unset and OSM disabled")
		return stats, nil
	}
	stats.Enabled = true
	stats.GoogleFirst = googleOn

	eligible := make([]int, 0, len(rows))
	for i, row := range rows {
		if EligibleClass(row.InferredClass) {
			eligible = append(eligible, i)
		}
	}
	sort.SliceStable(eligible, func(i, j int) bool {
		a, b := rows[eligible[i]], rows[eligible[j]]
		if a.EstYear1TaxSavings == b.EstYear1TaxSavings {
			return a.Folio < b.Folio
		}
		return a.EstYear1TaxSavings > b.EstYear1TaxSavings
	})
	stats.Eligible = len(eligible)

	cache := opt.Cache
	if cache == nil {
		cache = NewCache("", nil, DefaultTab, 10)
	}
	if err := cache.Load(); err != nil {
		return stats, err
	}

	placesLimit := opt.Limit
	osmLimit := opt.OSMLimit
	for _, idx := range eligible {
		row := &rows[idx]
		key := CacheKey(*row)
		if key != "" {
			if entry, ok := cache.Get(key); ok {
				applyEntry(row, entry)
				stats.CacheHits++
				if entry.Status == StatusMatched || entry.BusinessName != "" {
					stats.Matched++
				}
				continue
			}
		}

		query := Query(*row)
		if query == "" {
			stats.Errors++
			fmt.Fprintf(out, "enrich skip pid=%s: empty address\n", emptyID(row.PID, row.Folio))
			continue
		}

		var result Result
		var source string
		lookedUp := false

		if googleOn {
			if placesLimit <= 0 || stats.APICalls >= placesLimit {
				if !osmOn {
					stats.SkippedCap++
					continue
				}
			} else {
				if opt.Client == nil {
					return stats, fmt.Errorf("places client is required when GOOGLE_PLACES_API_KEY is set")
				}
				remaining := placesLimit - stats.APICalls
				got, calls, err := opt.Client.SearchText(query, remaining)
				stats.APICalls += calls
				if err != nil {
					stats.Errors++
					fmt.Fprintf(out, "places lookup pid=%s: %v\n", emptyID(row.PID, row.Folio), err)
					if !osmOn {
						continue
					}
				} else {
					lookedUp = true
					result = got
					if got.Matched {
						source = SourceGoogle
					}
				}
			}
		}

		if !result.Matched && osmOn {
			if osmLimit <= 0 || stats.OSMCalls >= osmLimit {
				if !lookedUp {
					stats.SkippedCap++
				}
				if lookedUp {
					entry := entryFromResult(key, query, result, source)
					applyEntry(row, entry)
					if key != "" {
						if err := cache.Put(entry); err != nil {
							return stats, err
						}
					}
				}
				continue
			}
			if opt.OSM == nil {
				return stats, fmt.Errorf("osm client is required when OSM enrichment is enabled")
			}
			got, err := opt.OSM.Lookup(row.Address)
			stats.OSMCalls++
			if err != nil {
				stats.Errors++
				fmt.Fprintf(out, "osm lookup pid=%s: %v\n", emptyID(row.PID, row.Folio), err)
				if lookedUp {
					entry := entryFromResult(key, query, result, source)
					applyEntry(row, entry)
					if key != "" {
						if err := cache.Put(entry); err != nil {
							return stats, err
						}
					}
				}
				continue
			}
			lookedUp = true
			if got.Matched {
				result = Result{
					BusinessName: got.BusinessName,
					BusinessType: got.BusinessType,
					Phone:        got.Phone,
					Website:      got.Website,
					Source:       SourceOSM,
					Matched:      true,
				}
				source = SourceOSM
			}
		}

		if !lookedUp {
			stats.SkippedCap++
			continue
		}

		entry := entryFromResult(key, query, result, source)
		if result.Matched {
			stats.Matched++
		}
		applyEntry(row, entry)
		if key != "" {
			if err := cache.Put(entry); err != nil {
				return stats, err
			}
		}
	}
	if err := cache.Flush(); err != nil {
		return stats, err
	}
	fmt.Fprintf(out, "enrichment eligible commercial rows: %d\n", stats.Eligible)
	fmt.Fprintf(out, "enrichment cache hits: %d\n", stats.CacheHits)
	if googleOn {
		fmt.Fprintf(out, "places live API calls: %d\n", stats.APICalls)
	}
	if osmOn {
		fmt.Fprintf(out, "osm live lookups: %d\n", stats.OSMCalls)
	}
	fmt.Fprintf(out, "enrichment matched businesses: %d\n", stats.Matched)
	fmt.Fprintf(out, "enrichment skipped due to limit: %d\n", stats.SkippedCap)
	if stats.Errors > 0 {
		fmt.Fprintf(out, "enrichment row errors: %d\n", stats.Errors)
	}
	return stats, nil
}

func entryFromResult(key, query string, result Result, source string) Entry {
	entry := Entry{
		PID:          key,
		BusinessName: result.BusinessName,
		BusinessType: result.BusinessType,
		Phone:        result.Phone,
		Website:      result.Website,
		Query:        query,
		Source:       source,
	}
	if result.Matched {
		entry.Status = StatusMatched
		if entry.Source == "" {
			entry.Source = result.Source
		}
	} else {
		entry.Status = StatusEmpty
		entry.Source = ""
	}
	return entry
}

func applyEntry(row *screen.Row, entry Entry) {
	row.BusinessName = entry.BusinessName
	row.BusinessType = entry.BusinessType
	row.Phone = entry.Phone
	row.Website = entry.Website
	row.Source = entry.Source
}

func emptyID(pid, folio string) string {
	if strings.TrimSpace(pid) != "" {
		return pid
	}
	return folio
}
