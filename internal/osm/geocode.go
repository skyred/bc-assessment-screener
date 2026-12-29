package osm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type nominatimHit struct {
	Lat         string           `json:"lat"`
	Lon         string           `json:"lon"`
	Class       string           `json:"class"`
	Type        string           `json:"type"`
	Name        string           `json:"name"`
	DisplayName string           `json:"display_name"`
	Address     nominatimAddress `json:"address"`
}

type nominatimAddress struct {
	HouseNumber string `json:"house_number"`
	Road        string `json:"road"`
	City        string `json:"city"`
}

func (c *Client) geocodeAddress(raw, query string) (lat, lon float64, civic, street string, err error) {
	civic = civicFromQuery(query)
	street = streetFromQuery(query)
	lat, lon, ok, err := c.geocodeOnce(query, civic)
	if err != nil {
		return 0, 0, civic, street, err
	}
	if ok {
		return lat, lon, civic, street, nil
	}
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return 0, 0, civic, street, nil
	}
	alt := alternateCivic(fields[0])
	if alt == "" {
		return 0, 0, civic, street, nil
	}
	altQuery := QueryAddress(alt + " " + strings.Join(fields[1:], " "))
	lat, lon, ok, err = c.geocodeOnce(altQuery, alt)
	if err != nil {
		return 0, 0, civic, street, err
	}
	if ok {
		return lat, lon, alt, streetFromQuery(altQuery), nil
	}
	return 0, 0, civic, street, nil
}

func (c *Client) geocodeOnce(query, wantCivic string) (float64, float64, bool, error) {
	u, err := url.Parse(c.NominatimURL + "/search")
	if err != nil {
		return 0, 0, false, err
	}
	q := u.Query()
	q.Set("q", query)
	q.Set("format", "jsonv2")
	q.Set("addressdetails", "1")
	q.Set("limit", "5")
	q.Set("countrycodes", "ca")
	u.RawQuery = q.Encode()

	body, err := c.retry("nominatim", func() ([]byte, int, time.Duration, error) {
		c.throttle(&c.lastNominatim, c.NominatimMinInterval)
		req, reqErr := http.NewRequest(http.MethodGet, u.String(), nil)
		if reqErr != nil {
			return nil, 0, 0, reqErr
		}
		return c.do(req)
	})
	if err != nil {
		return 0, 0, false, err
	}
	var hits []nominatimHit
	if len(strings.TrimSpace(string(body))) > 0 {
		if err := json.Unmarshal(body, &hits); err != nil {
			return 0, 0, false, fmt.Errorf("decode nominatim response: %w", err)
		}
	}
	hit, ok := pickGeocode(hits, wantCivic)
	if !ok {
		return 0, 0, false, nil
	}
	lat, err1 := strconv.ParseFloat(hit.Lat, 64)
	lon, err2 := strconv.ParseFloat(hit.Lon, 64)
	if err1 != nil || err2 != nil {
		return 0, 0, false, nil
	}
	return lat, lon, true, nil
}

func pickGeocode(hits []nominatimHit, wantCivic string) (nominatimHit, bool) {
	wantCivic = strings.TrimSpace(wantCivic)
	var fallback nominatimHit
	var haveFallback bool
	for _, hit := range hits {
		if !usableGeocode(hit) {
			continue
		}
		if wantCivic != "" && houseNumberMatch(hit.Address.HouseNumber, wantCivic) {
			return hit, true
		}
		if !haveFallback {
			fallback = hit
			haveFallback = true
		}
	}
	if haveFallback && strings.TrimSpace(fallback.Address.HouseNumber) != "" {
		return fallback, true
	}
	return nominatimHit{}, false
}

func usableGeocode(hit nominatimHit) bool {
	class := strings.ToLower(hit.Class)
	typ := strings.ToLower(hit.Type)
	switch class {
	case "boundary", "highway":
		return strings.TrimSpace(hit.Address.HouseNumber) != ""
	case "place":
		if typ == "city" || typ == "island" || typ == "town" || typ == "suburb" || typ == "state" || typ == "country" {
			return false
		}
	}
	return strings.TrimSpace(hit.Lat) != "" && strings.TrimSpace(hit.Lon) != ""
}

func houseNumberMatch(got, want string) bool {
	got = strings.TrimSpace(got)
	want = strings.TrimSpace(want)
	if got == "" || want == "" {
		return false
	}
	if strings.EqualFold(got, want) {
		return true
	}
	for _, part := range strings.FieldsFunc(got, func(r rune) bool {
		return r == ';' || r == ',' || r == '/'
	}) {
		if strings.EqualFold(strings.TrimSpace(part), want) {
			return true
		}
	}
	return false
}
