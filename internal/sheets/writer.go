package sheets

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/skyred/bc-assessment-screener/internal/screen"
)

type WriteOptions struct {
	ResultsTab       string
	CheckpointTab    string
	BatchSize        int
	FullRerun        bool
	ParcelJoin       bool
	History          bool
	ReportYear       int
	StopAfterBatches int
}

type WriteResult struct {
	Written      int
	Skipped      int
	Batches      int
	StoppedEarly bool
	ResumedFrom  int
}

type checkpoint struct {
	Status       string
	NextIndex    int
	WrittenCount int
	UpdatedAt    string
	FullRerun    bool
	ParcelJoin   bool
}

func WriteFlagged(client *Client, rows []screen.Row, opt WriteOptions) (WriteResult, error) {
	if opt.BatchSize < 1 {
		opt.BatchSize = 300
	}
	if opt.ResultsTab == "" {
		opt.ResultsTab = "Flagged Properties"
	}
	if opt.CheckpointTab == "" {
		opt.CheckpointTab = "_checkpoint"
	}

	if opt.FullRerun {
		if err := client.ClearSheet(opt.ResultsTab); err != nil {
			return WriteResult{}, err
		}
		if err := client.ClearSheet(opt.CheckpointTab); err != nil {
			return WriteResult{}, err
		}
	} else {
		if err := client.EnsureSheet(opt.ResultsTab); err != nil {
			return WriteResult{}, err
		}
		if err := client.EnsureSheet(opt.CheckpointTab); err != nil {
			return WriteResult{}, err
		}
	}

	existing, err := client.ReadValues(opt.ResultsTab)
	if err != nil {
		return WriteResult{}, err
	}
	header := screen.Header(opt.ParcelJoin, opt.History, opt.ReportYear)
	if len(existing) == 0 {
		if err := client.WriteValues(opt.ResultsTab, "A1", [][]string{header}); err != nil {
			return WriteResult{}, err
		}
		existing = [][]string{header}
	}

	writtenKeys := existingKeys(existing)
	cp, err := readCheckpoint(client, opt.CheckpointTab)
	if err != nil {
		return WriteResult{}, err
	}

	result := WriteResult{ResumedFrom: len(writtenKeys)}
	pending := make([]screen.Row, 0, len(rows))
	for _, row := range rows {
		key := row.Key
		if key == "" {
			key = row.Folio
		}
		if key != "" {
			if _, ok := writtenKeys[key]; ok {
				result.Skipped++
				continue
			}
			if row.Folio != "" {
				if _, ok := writtenKeys[row.Folio]; ok {
					result.Skipped++
					continue
				}
			}
			if row.PID != "" {
				if _, ok := writtenKeys[row.PID]; ok {
					result.Skipped++
					continue
				}
			}
		}
		pending = append(pending, row)
	}

	if err := writeCheckpoint(client, opt.CheckpointTab, checkpoint{
		Status:       "running",
		NextIndex:    cp.NextIndex,
		WrittenCount: len(writtenKeys),
		UpdatedAt:    time.Now().UTC().Format(time.RFC3339),
		ParcelJoin:   opt.ParcelJoin,
	}); err != nil {
		return result, err
	}

	for i := 0; i < len(pending); i += opt.BatchSize {
		end := i + opt.BatchSize
		if end > len(pending) {
			end = len(pending)
		}
		batch := pending[i:end]
		values := make([][]string, 0, len(batch))
		for _, row := range batch {
			values = append(values, row.Values(opt.ParcelJoin, opt.History))
		}
		if err := client.AppendValues(opt.ResultsTab, values); err != nil {
			return result, err
		}
		for _, row := range batch {
			if row.Key != "" {
				writtenKeys[row.Key] = struct{}{}
			}
			if row.Folio != "" {
				writtenKeys[row.Folio] = struct{}{}
			}
		}
		result.Written += len(batch)
		result.Batches++
		if err := writeCheckpoint(client, opt.CheckpointTab, checkpoint{
			Status:       "running",
			NextIndex:    result.Skipped + result.Written,
			WrittenCount: countDataRows(writtenKeys, rows),
			UpdatedAt:    time.Now().UTC().Format(time.RFC3339),
			ParcelJoin:   opt.ParcelJoin,
		}); err != nil {
			return result, err
		}
		if opt.StopAfterBatches > 0 && result.Batches >= opt.StopAfterBatches {
			result.StoppedEarly = true
			return result, nil
		}
	}

	if err := writeCheckpoint(client, opt.CheckpointTab, checkpoint{
		Status:       "complete",
		NextIndex:    len(rows),
		WrittenCount: countSheetDataRows(client, opt.ResultsTab),
		UpdatedAt:    time.Now().UTC().Format(time.RFC3339),
		ParcelJoin:   opt.ParcelJoin,
	}); err != nil {
		return result, err
	}
	return result, nil
}

func existingKeys(values [][]string) map[string]struct{} {
	keys := map[string]struct{}{}
	if len(values) == 0 {
		return keys
	}
	header := values[0]
	folioIdx, pidIdx := -1, -1
	for i, h := range header {
		switch strings.ToLower(strings.TrimSpace(h)) {
		case "folio":
			folioIdx = i
		case "pid":
			pidIdx = i
		}
	}
	for _, rec := range values[1:] {
		if folioIdx >= 0 && folioIdx < len(rec) {
			if f := strings.TrimSpace(rec[folioIdx]); f != "" {
				keys[f] = struct{}{}
				keys["folio:"+f] = struct{}{}
			}
		}
		if pidIdx >= 0 && pidIdx < len(rec) {
			if p := strings.TrimSpace(rec[pidIdx]); p != "" {
				keys[p] = struct{}{}
				keys["pid:"+p] = struct{}{}
			}
		}
	}
	return keys
}

func readCheckpoint(client *Client, tab string) (checkpoint, error) {
	values, err := client.ReadValues(tab)
	if err != nil {
		return checkpoint{}, err
	}
	cp := checkpoint{}
	for _, rec := range values {
		if len(rec) < 2 {
			continue
		}
		switch rec[0] {
		case "status":
			cp.Status = rec[1]
		case "next_index":
			cp.NextIndex, _ = strconv.Atoi(rec[1])
		case "written_count":
			cp.WrittenCount, _ = strconv.Atoi(rec[1])
		case "updated_at":
			cp.UpdatedAt = rec[1]
		}
	}
	return cp, nil
}

func writeCheckpoint(client *Client, tab string, cp checkpoint) error {
	values := [][]string{
		{"key", "value"},
		{"status", cp.Status},
		{"next_index", strconv.Itoa(cp.NextIndex)},
		{"written_count", strconv.Itoa(cp.WrittenCount)},
		{"updated_at", cp.UpdatedAt},
		{"parcel_join", strconv.FormatBool(cp.ParcelJoin)},
	}
	if err := client.ClearSheet(tab); err != nil {
		return err
	}
	return client.WriteValues(tab, "A1", values)
}

func countDataRows(keys map[string]struct{}, rows []screen.Row) int {
	n := 0
	seen := map[string]struct{}{}
	for _, row := range rows {
		id := row.Folio
		if id == "" {
			id = row.PID
		}
		if id == "" {
			continue
		}
		if _, ok := keys[id]; ok {
			if _, dup := seen[id]; !dup {
				seen[id] = struct{}{}
				n++
			}
		}
	}
	return n
}

func countSheetDataRows(client *Client, tab string) int {
	values, err := client.ReadValues(tab)
	if err != nil || len(values) == 0 {
		return 0
	}
	return len(values) - 1
}

func FormatWriteResult(r WriteResult) string {
	status := "complete"
	if r.StoppedEarly {
		status = "stopped"
	}
	return fmt.Sprintf("sheets write %s: wrote %d rows in %d batches, skipped %d already present, resumed_from=%d", status, r.Written, r.Batches, r.Skipped, r.ResumedFrom)
}
