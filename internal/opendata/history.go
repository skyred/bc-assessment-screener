package opendata

import (
	"bufio"
	"encoding/csv"
	"fmt"
	"io"
	"strings"
)

type HistoryRecord struct {
	Total float64
	Imp   float64
	Tax   float64
}

func LoadHistoryByPID(csvPath, dataURL string, pids map[string]struct{}) (map[string]HistoryRecord, error) {
	if len(pids) == 0 {
		return map[string]HistoryRecord{}, nil
	}
	rc, err := openSource(csvPath, dataURL)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return ParseHistoryByPID(rc, pids)
}

func ParseHistoryByPID(r io.Reader, pids map[string]struct{}) (map[string]HistoryRecord, error) {
	br := bufio.NewReader(r)
	if bom, err := br.Peek(3); err == nil && len(bom) == 3 && bom[0] == 0xef && bom[1] == 0xbb && bom[2] == 0xbf {
		_, _ = br.Discard(3)
	}
	headerLine, err := br.ReadString('\n')
	if err != nil && err != io.EOF {
		return nil, fmt.Errorf("history CSV header: %w", err)
	}
	headerLine = strings.TrimRight(headerLine, "\r\n")
	if strings.TrimSpace(headerLine) == "" {
		return nil, fmt.Errorf("empty CSV")
	}
	delim := detectDelimiter(headerLine)
	cr := csv.NewReader(io.MultiReader(strings.NewReader(headerLine+"\n"), br))
	cr.Comma = delim
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	cr.ReuseRecord = true

	header, err := cr.Read()
	if err != nil {
		return nil, fmt.Errorf("history CSV header: %w", err)
	}
	idx := indexHeader(header)
	if _, ok := idx["pid"]; !ok {
		return nil, fmt.Errorf("history CSV missing required column %q", "pid")
	}

	out := make(map[string]HistoryRecord)
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		pid := field(rec, idx, "pid")
		if pid == "" {
			continue
		}
		if _, ok := pids[pid]; !ok {
			continue
		}
		land := parseFloat(field(rec, idx, "current_land_value"))
		imp := parseFloat(field(rec, idx, "current_improvement_value"))
		out[pid] = HistoryRecord{
			Total: land + imp,
			Imp:   imp,
			Tax:   parseFloat(field(rec, idx, "tax_levy")),
		}
	}
	return out, nil
}
