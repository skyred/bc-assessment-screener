package sheets

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/skyred/bc-assessment-screener/internal/screen"
)

type mockSheets struct {
	mu     sync.Mutex
	sheets map[string][][]string
	ids    map[string]int
	nextID int
}

func newMockSheets() *mockSheets {
	return &mockSheets{
		sheets: map[string][][]string{},
		ids:    map[string]int{},
		nextID: 1,
	}
}

func (m *mockSheets) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()

	path := r.URL.Path
	switch {
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/v4/spreadsheets/") && !strings.Contains(path, "/values/"):
		m.writeSpreadsheet(w)
	case r.Method == http.MethodPost && strings.HasSuffix(path, ":batchUpdate"):
		m.handleBatchUpdate(w, r)
	case r.Method == http.MethodGet && strings.Contains(path, "/values/"):
		m.handleGetValues(w, r)
	case r.Method == http.MethodPut && strings.Contains(path, "/values/"):
		m.handlePutValues(w, r)
	case r.Method == http.MethodPost && strings.HasSuffix(path, ":append"):
		m.handleAppend(w, r)
	case r.Method == http.MethodPost && strings.HasSuffix(path, ":clear"):
		m.handleClear(w, r)
	default:
		http.Error(w, "unhandled "+r.Method+" "+path, http.StatusNotFound)
	}
}

func (m *mockSheets) writeSpreadsheet(w http.ResponseWriter) {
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

func (m *mockSheets) handleBatchUpdate(w http.ResponseWriter, r *http.Request) {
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

func (m *mockSheets) handleGetValues(w http.ResponseWriter, r *http.Request) {
	title := sheetFromValuesPath(r.URL.Path)
	_ = json.NewEncoder(w).Encode(map[string]any{"values": m.sheets[title]})
}

func (m *mockSheets) handlePutValues(w http.ResponseWriter, r *http.Request) {
	title := sheetFromValuesPath(r.URL.Path)
	var vr valueRange
	_ = json.NewDecoder(r.Body).Decode(&vr)
	m.ensure(title)
	m.sheets[title] = append([][]string(nil), vr.Values...)
	_ = json.NewEncoder(w).Encode(map[string]any{"updatedRows": len(vr.Values)})
}

func (m *mockSheets) handleAppend(w http.ResponseWriter, r *http.Request) {
	title := sheetFromValuesPath(strings.TrimSuffix(r.URL.Path, ":append"))
	var vr valueRange
	_ = json.NewDecoder(r.Body).Decode(&vr)
	m.ensure(title)
	m.sheets[title] = append(m.sheets[title], vr.Values...)
	_ = json.NewEncoder(w).Encode(map[string]any{"updates": map[string]any{"updatedRows": len(vr.Values)}})
}

func (m *mockSheets) handleClear(w http.ResponseWriter, r *http.Request) {
	title := sheetFromValuesPath(strings.TrimSuffix(r.URL.Path, ":clear"))
	m.ensure(title)
	m.sheets[title] = nil
	_ = json.NewEncoder(w).Encode(map[string]any{"clearedRange": title})
}

func (m *mockSheets) ensure(title string) {
	if _, ok := m.ids[title]; !ok {
		m.ids[title] = m.nextID
		m.nextID++
	}
}

func (m *mockSheets) dataRows(title string) [][]string {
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

func sheetFromValuesPath(path string) string {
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
	rest = strings.Trim(rest, "'")
	return rest
}

func TestWriteResumeAndFullRerun(t *testing.T) {
	mock := newMockSheets()
	srv := httptest.NewServer(mock)
	defer srv.Close()

	client := NewClient(srv.Client(), srv.URL, "sheet-123", StaticToken("test-token"))
	rows := sampleRows(5)
	opt := WriteOptions{
		ResultsTab:    "Flagged Properties",
		CheckpointTab: "_checkpoint",
		BatchSize:     2,
		ParcelJoin:    false,
	}

	opt.StopAfterBatches = 1
	first, err := WriteFlagged(client, rows, opt)
	if err != nil {
		t.Fatal(err)
	}
	if !first.StoppedEarly || first.Written != 2 || first.Batches != 1 {
		t.Fatalf("first write: %+v", first)
	}
	if got := len(mock.dataRows("Flagged Properties")); got != 2 {
		t.Fatalf("after stop, sheet has %d data rows", got)
	}

	opt.StopAfterBatches = 0
	second, err := WriteFlagged(client, rows, opt)
	if err != nil {
		t.Fatal(err)
	}
	if second.Written != 3 || second.Skipped != 2 {
		t.Fatalf("resume write: %+v", second)
	}
	data := mock.dataRows("Flagged Properties")
	if len(data) != 5 {
		t.Fatalf("resume produced %d rows, want 5", len(data))
	}
	if dups := duplicateFolios(data); len(dups) > 0 {
		t.Fatalf("duplicate folios after resume: %v", dups)
	}

	opt.FullRerun = true
	third, err := WriteFlagged(client, rows, opt)
	if err != nil {
		t.Fatal(err)
	}
	if third.Written != 5 || third.Skipped != 0 {
		t.Fatalf("full rerun: %+v", third)
	}
	data = mock.dataRows("Flagged Properties")
	if len(data) != 5 {
		t.Fatalf("full rerun produced %d rows, want 5", len(data))
	}
	if dups := duplicateFolios(data); len(dups) > 0 {
		t.Fatalf("duplicate folios after full rerun: %v", dups)
	}

	cp := mock.sheets["_checkpoint"]
	if len(cp) == 0 {
		t.Fatal("checkpoint tab empty after full rerun")
	}
}

func TestBatchedWrites(t *testing.T) {
	mock := newMockSheets()
	srv := httptest.NewServer(mock)
	defer srv.Close()
	client := NewClient(srv.Client(), srv.URL, "sheet-123", StaticToken("test-token"))
	rows := sampleRows(5)
	res, err := WriteFlagged(client, rows, WriteOptions{BatchSize: 2, ResultsTab: "Flagged Properties", CheckpointTab: "_checkpoint"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Batches != 3 || res.Written != 5 {
		t.Fatalf("batched write: %+v", res)
	}
}

func sampleRows(n int) []screen.Row {
	rows := make([]screen.Row, n)
	for i := 0; i < n; i++ {
		folio := "F" + string(rune('A'+i))
		rows[i] = screen.Row{
			Key:           "folio:" + folio,
			InferredClass: "Class 6 (Business/Other)",
			PID:           "PID-" + folio,
			Folio:         folio,
			Address:       "TEST",
			FlagReasons:   "yoy_excess",
			RunTimestamp:  "2026-12-28T00:00:00Z",
		}
	}
	return rows
}

func duplicateFolios(rows [][]string) []string {
	seen := map[string]int{}
	var dups []string
	for _, rec := range rows {
		if len(rec) < 5 {
			continue
		}
		folio := rec[4]
		seen[folio]++
		if seen[folio] == 2 {
			dups = append(dups, folio)
		}
	}
	return dups
}

func TestAuthHeaderSent(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"sheets":[]}`)
	}))
	defer srv.Close()
	client := NewClient(srv.Client(), srv.URL, "abc", StaticToken("secret-token"))
	_, err := client.getSpreadsheet()
	if err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer secret-token" {
		t.Fatalf("auth header %q", gotAuth)
	}
}
