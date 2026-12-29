package osm

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultNominatimURL = "https://nominatim.openstreetmap.org"
	DefaultOverpassURL  = "https://overpass-api.de/api/interpreter"
	DefaultRetries      = 3
	DefaultRadiusM      = 50
	nominatimInterval   = time.Second
	overpassInterval    = time.Second
	maxBackoff          = 30 * time.Second
)

type Client struct {
	HTTP                 *http.Client
	NominatimURL         string
	OverpassURL          string
	UserAgent            string
	MaxRetries           int
	Backoff              time.Duration
	RadiusM              int
	NominatimMinInterval time.Duration
	OverpassMinInterval  time.Duration
	Sleep                func(time.Duration)
	Now                  func() time.Time

	lastNominatim time.Time
	lastOverpass  time.Time
}

type Result struct {
	BusinessName string
	BusinessType string
	Phone        string
	Website      string
	Matched      bool
}

func DefaultUserAgent(contactEmail string) string {
	ua := "bc-assessment-screener/1.0 (https://github.com/skyred/bc-assessment-screener"
	if email := strings.TrimSpace(contactEmail); email != "" {
		ua += "; " + email
	}
	return ua + ")"
}

func NewClient(httpClient *http.Client, nominatimURL, overpassURL, userAgent string) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 45 * time.Second}
	}
	if strings.TrimSpace(nominatimURL) == "" {
		nominatimURL = DefaultNominatimURL
	}
	if strings.TrimSpace(overpassURL) == "" {
		overpassURL = DefaultOverpassURL
	}
	if strings.TrimSpace(userAgent) == "" {
		userAgent = DefaultUserAgent("")
	}
	return &Client{
		HTTP:                 httpClient,
		NominatimURL:         strings.TrimRight(nominatimURL, "/"),
		OverpassURL:          overpassURL,
		UserAgent:            userAgent,
		MaxRetries:           DefaultRetries,
		Backoff:              time.Second,
		RadiusM:              DefaultRadiusM,
		NominatimMinInterval: nominatimInterval,
		OverpassMinInterval:  overpassInterval,
		Sleep:                time.Sleep,
		Now:                  time.Now,
	}
}

func (c *Client) Lookup(address string) (Result, error) {
	query := QueryAddress(address)
	if query == "" {
		return Result{}, fmt.Errorf("empty osm query")
	}
	lat, lon, civic, street, err := c.geocodeAddress(address, query)
	if err != nil {
		return Result{}, err
	}
	if lat == 0 && lon == 0 {
		return Result{}, nil
	}
	return c.nearbyPOI(lat, lon, civic, street)
}

func (c *Client) do(req *http.Request) ([]byte, int, time.Duration, error) {
	req.Header.Set("User-Agent", c.UserAgent)
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, 0, 0, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return body, resp.StatusCode, parseRetryAfter(resp.Header.Get("Retry-After")), nil
}

func (c *Client) retry(kind string, fn func() ([]byte, int, time.Duration, error)) ([]byte, error) {
	retries := c.MaxRetries
	if retries < 0 {
		retries = 0
	}
	backoff := c.Backoff
	if backoff <= 0 {
		backoff = time.Second
	}
	sleep := c.sleep()
	var lastErr error
	for attempt := 0; attempt <= retries; attempt++ {
		body, status, retryAfter, err := fn()
		if err == nil && status >= 200 && status < 300 {
			return body, nil
		}
		if err != nil {
			lastErr = err
		} else {
			lastErr = fmt.Errorf("%s HTTP %d", kind, status)
		}
		if !retryable(status, err) || attempt == retries {
			return nil, lastErr
		}
		wait := backoff << attempt
		if status == http.StatusTooManyRequests && wait < 5*time.Second && c.Backoff >= time.Second {
			wait = 5 * time.Second
		}
		if retryAfter > wait {
			wait = retryAfter
		}
		if wait > maxBackoff {
			wait = maxBackoff
		}
		sleep(wait)
	}
	return nil, lastErr
}

func (c *Client) throttle(last *time.Time, min time.Duration) {
	if min <= 0 {
		return
	}
	now := c.now()
	if !last.IsZero() {
		elapsed := now.Sub(*last)
		if elapsed < min {
			c.sleep()(min - elapsed)
			now = c.now()
		}
	}
	*last = now
}

func (c *Client) sleep() func(time.Duration) {
	if c.Sleep != nil {
		return c.Sleep
	}
	return time.Sleep
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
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
		if d > maxBackoff {
			return maxBackoff
		}
		return d
	}
	return 0
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
