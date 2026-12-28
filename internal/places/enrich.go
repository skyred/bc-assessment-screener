package places

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/skyred/bc-assessment-screener/internal/classify"
	"github.com/skyred/bc-assessment-screener/internal/screen"
)

type Stats struct {
	Enabled    bool
	Eligible   int
	CacheHits  int
	APICalls   int
	Matched    int
	SkippedCap int
	Errors     int
}

type EnrichOptions struct {
	APIKey string
	Limit  int
	Client *Client
	Cache  *Cache
	Out    io.Writer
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
	if strings.TrimSpace(opt.APIKey) == "" {
		fmt.Fprintln(out, "places enrichment skipped: GOOGLE_PLACES_API_KEY unset")
		return stats, nil
	}
	stats.Enabled = true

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

	limit := opt.Limit
	client := opt.Client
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
		if limit <= 0 || stats.APICalls >= limit {
			stats.SkippedCap++
			continue
		}
		query := Query(*row)
		if query == "" {
			stats.Errors++
			fmt.Fprintf(out, "places skip pid=%s: empty address\n", emptyID(row.PID, row.Folio))
			continue
		}
		if client == nil {
			return stats, fmt.Errorf("places client is required when GOOGLE_PLACES_API_KEY is set")
		}
		remaining := limit - stats.APICalls
		result, calls, err := client.SearchText(query, remaining)
		stats.APICalls += calls
		if err != nil {
			stats.Errors++
			fmt.Fprintf(out, "places lookup pid=%s: %v\n", emptyID(row.PID, row.Folio), err)
			continue
		}
		entry := Entry{
			PID:          key,
			BusinessName: result.BusinessName,
			BusinessType: result.BusinessType,
			Phone:        result.Phone,
			Website:      result.Website,
			Query:        query,
		}
		if result.Matched {
			entry.Status = StatusMatched
			stats.Matched++
		} else {
			entry.Status = StatusEmpty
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
	fmt.Fprintf(out, "places eligible commercial rows: %d\n", stats.Eligible)
	fmt.Fprintf(out, "places cache hits: %d\n", stats.CacheHits)
	fmt.Fprintf(out, "places live API calls: %d\n", stats.APICalls)
	fmt.Fprintf(out, "places matched businesses: %d\n", stats.Matched)
	fmt.Fprintf(out, "places skipped due to limit: %d\n", stats.SkippedCap)
	if stats.Errors > 0 {
		fmt.Fprintf(out, "places row errors: %d\n", stats.Errors)
	}
	return stats, nil
}

func applyEntry(row *screen.Row, entry Entry) {
	row.BusinessName = entry.BusinessName
	row.BusinessType = entry.BusinessType
	row.Phone = entry.Phone
	row.Website = entry.Website
}

func emptyID(pid, folio string) string {
	if strings.TrimSpace(pid) != "" {
		return pid
	}
	return folio
}
