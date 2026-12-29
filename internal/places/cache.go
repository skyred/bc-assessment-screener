package places

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/skyred/bc-assessment-screener/internal/sheets"
)

const (
	StatusMatched = "matched"
	StatusEmpty   = "empty"
	DefaultTab    = "_places_cache"
	SourceGoogle  = "google"
	SourceOSM     = "osm"
)

var cacheHeader = []string{"pid", "business_name", "business_type", "phone", "website", "status", "queried_at", "query", "source"}

type Entry struct {
	PID          string `json:"pid"`
	BusinessName string `json:"business_name"`
	BusinessType string `json:"business_type"`
	Phone        string `json:"phone"`
	Website      string `json:"website"`
	Status       string `json:"status"`
	QueriedAt    string `json:"queried_at"`
	Query        string `json:"query"`
	Source       string `json:"source"`
}

type cacheFile struct {
	Entries map[string]Entry `json:"entries"`
}

type Cache struct {
	entries map[string]Entry
	file    string
	sheets  *sheets.Client
	tab     string
	pending []Entry
	batch   int
}

func NewCache(file string, client *sheets.Client, tab string, batch int) *Cache {
	if tab == "" {
		tab = DefaultTab
	}
	if batch < 1 {
		batch = 10
	}
	return &Cache{
		entries: map[string]Entry{},
		file:    strings.TrimSpace(file),
		sheets:  client,
		tab:     tab,
		batch:   batch,
	}
}

func (c *Cache) Load() error {
	if c.file != "" {
		if err := c.loadFile(); err != nil {
			return err
		}
	}
	if c.sheets != nil {
		if err := c.loadSheets(); err != nil {
			return err
		}
	}
	return nil
}

func (c *Cache) Get(pid string) (Entry, bool) {
	pid = strings.TrimSpace(pid)
	if pid == "" {
		return Entry{}, false
	}
	e, ok := c.entries[pid]
	return e, ok
}

func (c *Cache) Put(entry Entry) error {
	entry.PID = strings.TrimSpace(entry.PID)
	if entry.PID == "" {
		return nil
	}
	if entry.QueriedAt == "" {
		entry.QueriedAt = time.Now().UTC().Format(time.RFC3339)
	}
	if entry.Status == "" {
		if entry.BusinessName != "" || entry.BusinessType != "" || entry.Phone != "" || entry.Website != "" {
			entry.Status = StatusMatched
		} else {
			entry.Status = StatusEmpty
		}
	}
	c.entries[entry.PID] = entry
	c.pending = append(c.pending, entry)
	if len(c.pending) >= c.batch {
		return c.Flush()
	}
	return nil
}

func (c *Cache) Flush() error {
	if len(c.pending) == 0 {
		if c.file != "" {
			return c.writeFile()
		}
		return nil
	}
	if c.file != "" {
		if err := c.writeFile(); err != nil {
			return err
		}
	}
	if c.sheets != nil {
		if err := c.appendSheets(c.pending); err != nil {
			return err
		}
	}
	c.pending = nil
	return nil
}

func (c *Cache) loadFile() error {
	data, err := os.ReadFile(c.file)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read places cache %s: %w", c.file, err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil
	}
	var parsed cacheFile
	if err := json.Unmarshal(data, &parsed); err != nil {
		return fmt.Errorf("parse places cache %s: %w", c.file, err)
	}
	for pid, entry := range parsed.Entries {
		if strings.TrimSpace(pid) == "" {
			pid = entry.PID
		}
		pid = strings.TrimSpace(pid)
		if pid == "" {
			continue
		}
		entry.PID = pid
		c.entries[pid] = entry
	}
	return nil
}

func (c *Cache) writeFile() error {
	if dir := filepath.Dir(c.file); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	payload := cacheFile{Entries: c.entries}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	tmp := c.file + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("write places cache %s: %w", c.file, err)
	}
	if err := os.Rename(tmp, c.file); err != nil {
		return fmt.Errorf("replace places cache %s: %w", c.file, err)
	}
	return nil
}

func (c *Cache) loadSheets() error {
	values, err := c.sheets.ReadValues(c.tab)
	if err != nil {
		return fmt.Errorf("read places cache tab: %w", err)
	}
	if len(values) == 0 {
		return c.sheets.WriteValues(c.tab, "A1", [][]string{cacheHeader})
	}
	start := 0
	if looksLikeCacheHeader(values[0]) {
		start = 1
	} else {
		if err := c.sheets.WriteValues(c.tab, "A1", [][]string{cacheHeader}); err != nil {
			return err
		}
	}
	for _, rec := range values[start:] {
		entry := entryFromRow(rec)
		if entry.PID == "" {
			continue
		}
		c.entries[entry.PID] = entry
	}
	return nil
}

func (c *Cache) appendSheets(entries []Entry) error {
	if err := c.sheets.EnsureSheet(c.tab); err != nil {
		return err
	}
	existing, err := c.sheets.ReadValues(c.tab)
	if err != nil {
		return err
	}
	if len(existing) == 0 || !looksLikeCacheHeader(existing[0]) {
		if err := c.sheets.WriteValues(c.tab, "A1", [][]string{cacheHeader}); err != nil {
			return err
		}
	}
	rows := make([][]string, 0, len(entries))
	for _, entry := range entries {
		rows = append(rows, entryRow(entry))
	}
	return c.sheets.AppendValues(c.tab, rows)
}

func looksLikeCacheHeader(rec []string) bool {
	if len(rec) == 0 {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(rec[0]), "pid")
}

func entryFromRow(rec []string) Entry {
	get := func(i int) string {
		if i < len(rec) {
			return strings.TrimSpace(rec[i])
		}
		return ""
	}
	return Entry{
		PID:          get(0),
		BusinessName: get(1),
		BusinessType: get(2),
		Phone:        get(3),
		Website:      get(4),
		Status:       get(5),
		QueriedAt:    get(6),
		Query:        get(7),
		Source:       get(8),
	}
}

func entryRow(e Entry) []string {
	return []string{e.PID, e.BusinessName, e.BusinessType, e.Phone, e.Website, e.Status, e.QueriedAt, e.Query, e.Source}
}
