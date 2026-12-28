package opendata

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

func LoadProperties(csvPath, dataURL string) ([]Property, error) {
	rc, err := openSource(csvPath, dataURL)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	props, err := ParseProperties(rc)
	if err != nil {
		return nil, err
	}
	if len(props) == 0 {
		return nil, fmt.Errorf("no property rows loaded")
	}
	return props, nil
}

func openSource(path, dataURL string) (io.ReadCloser, error) {
	if path != "" {
		f, err := os.Open(path)
		if err != nil {
			return nil, fmt.Errorf("open CSV %s: %w", path, err)
		}
		return f, nil
	}
	if dataURL == "" {
		return nil, fmt.Errorf("no CSV_PATH or DATA_URL configured")
	}
	client := &http.Client{Timeout: 5 * time.Minute}
	req, err := http.NewRequest(http.MethodGet, dataURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "bc-assessment-screener/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", dataURL, err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("download %s: HTTP %d", dataURL, resp.StatusCode)
	}
	return resp.Body, nil
}
