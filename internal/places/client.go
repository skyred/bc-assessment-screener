package places

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultBaseURL = "https://places.googleapis.com"
	SearchPath     = "/v1/places:searchText"
	FieldMask      = "places.displayName,places.primaryType,places.primaryTypeDisplayName,places.nationalPhoneNumber,places.websiteUri"
	DefaultRetries = 3
)

type Client struct {
	HTTP       *http.Client
	BaseURL    string
	APIKey     string
	MaxRetries int
	Backoff    time.Duration
	Sleep      func(time.Duration)
}

type Result struct {
	BusinessName string
	BusinessType string
	Phone        string
	Website      string
	Source       string
	Matched      bool
}

type searchRequest struct {
	TextQuery string `json:"textQuery"`
	PageSize  int    `json:"pageSize"`
}

type searchResponse struct {
	Places []place `json:"places"`
}

type place struct {
	DisplayName            localizedText `json:"displayName"`
	PrimaryType            string        `json:"primaryType"`
	PrimaryTypeDisplayName localizedText `json:"primaryTypeDisplayName"`
	NationalPhoneNumber    string        `json:"nationalPhoneNumber"`
	WebsiteURI             string        `json:"websiteUri"`
}

type localizedText struct {
	Text         string `json:"text"`
	LanguageCode string `json:"languageCode"`
}

func NewClient(httpClient *http.Client, baseURL, apiKey string) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultBaseURL
	}
	return &Client{
		HTTP:       httpClient,
		BaseURL:    strings.TrimRight(baseURL, "/"),
		APIKey:     apiKey,
		MaxRetries: DefaultRetries,
		Backoff:    400 * time.Millisecond,
		Sleep:      time.Sleep,
	}
}

func (c *Client) SearchText(query string, remainingCalls int) (Result, int, error) {
	if remainingCalls <= 0 {
		return Result{}, 0, fmt.Errorf("places call budget exhausted")
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return Result{}, 0, fmt.Errorf("empty places query")
	}

	body, err := json.Marshal(searchRequest{TextQuery: query, PageSize: 1})
	if err != nil {
		return Result{}, 0, err
	}

	retries := c.MaxRetries
	if retries < 0 {
		retries = 0
	}
	backoff := c.Backoff
	if backoff <= 0 {
		backoff = 400 * time.Millisecond
	}
	sleep := c.Sleep
	if sleep == nil {
		sleep = time.Sleep
	}

	calls := 0
	var lastErr error
	for attempt := 0; attempt <= retries; attempt++ {
		if calls >= remainingCalls {
			if lastErr != nil {
				return Result{}, calls, lastErr
			}
			return Result{}, calls, fmt.Errorf("places call budget exhausted")
		}
		res, status, retryAfter, err := c.doSearch(body)
		calls++
		if err == nil && status >= 200 && status < 300 {
			return res, calls, nil
		}
		if err != nil {
			lastErr = err
		} else {
			lastErr = fmt.Errorf("places searchText HTTP %d", status)
		}
		if !retryable(status, err) || attempt == retries || calls >= remainingCalls {
			return Result{}, calls, lastErr
		}
		wait := backoff << attempt
		if retryAfter > wait {
			wait = retryAfter
		}
		sleep(wait)
	}
	return Result{}, calls, lastErr
}

func (c *Client) doSearch(body []byte) (Result, int, time.Duration, error) {
	req, err := http.NewRequest(http.MethodPost, c.BaseURL+SearchPath, bytes.NewReader(body))
	if err != nil {
		return Result{}, 0, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Goog-Api-Key", c.APIKey)
	req.Header.Set("X-Goog-FieldMask", FieldMask)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Result{}, 0, 0, err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Result{}, resp.StatusCode, retryAfter, nil
	}
	var parsed searchResponse
	if len(bytes.TrimSpace(respBody)) > 0 {
		if err := json.Unmarshal(respBody, &parsed); err != nil {
			return Result{}, resp.StatusCode, retryAfter, fmt.Errorf("decode places response: %w", err)
		}
	}
	if len(parsed.Places) == 0 {
		return Result{}, resp.StatusCode, retryAfter, nil
	}
	p := parsed.Places[0]
	out := Result{
		BusinessName: strings.TrimSpace(p.DisplayName.Text),
		BusinessType: firstNonEmpty(strings.TrimSpace(p.PrimaryTypeDisplayName.Text), strings.TrimSpace(p.PrimaryType)),
		Phone:        strings.TrimSpace(p.NationalPhoneNumber),
		Website:      strings.TrimSpace(p.WebsiteURI),
	}
	out.Matched = out.BusinessName != "" || out.BusinessType != "" || out.Phone != "" || out.Website != ""
	if out.Matched {
		out.Source = SourceGoogle
	}
	return out, resp.StatusCode, retryAfter, nil
}

func retryable(status int, err error) bool {
	if err != nil && status == 0 {
		return true
	}
	return status == http.StatusTooManyRequests || status >= 500
}

func parseRetryAfter(v string) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if secs, err := strconv.Atoi(v); err == nil && secs > 0 {
		d := time.Duration(secs) * time.Second
		if d > 8*time.Second {
			return 8 * time.Second
		}
		return d
	}
	return 0
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
