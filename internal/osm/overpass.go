package osm

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type overpassResponse struct {
	Elements []overpassElement `json:"elements"`
}

type overpassElement struct {
	Type   string            `json:"type"`
	ID     int64             `json:"id"`
	Lat    float64           `json:"lat"`
	Lon    float64           `json:"lon"`
	Center *overpassCenter   `json:"center"`
	Tags   map[string]string `json:"tags"`
}

type overpassCenter struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

var skipAmenity = map[string]struct{}{
	"parking": {}, "parking_space": {}, "parking_entrance": {},
	"bicycle_parking": {}, "motorcycle_parking": {},
	"toilets": {}, "drinking_water": {}, "bench": {},
	"waste_basket": {}, "waste_disposal": {}, "recycling": {},
	"vending_machine": {}, "atm": {}, "charging_station": {},
	"post_box": {}, "telephone": {}, "fountain": {},
	"shelter": {}, "shower": {}, "bbq": {},
	"hunting_stand": {}, "watering_place": {},
	"public_bookcase": {}, "give_box": {}, "parcel_locker": {},
	"clock": {}, "lounger": {}, "device_charging_station": {},
}

func (c *Client) nearbyPOI(lat, lon float64, civic, street string) (Result, error) {
	radius := c.RadiusM
	if radius <= 0 {
		radius = DefaultRadiusM
	}
	query := overpassQuery(lat, lon, radius)
	form := url.Values{}
	form.Set("data", query)

	body, err := c.retry("overpass", func() ([]byte, int, time.Duration, error) {
		c.throttle(&c.lastOverpass, c.OverpassMinInterval)
		req, reqErr := http.NewRequest(http.MethodPost, c.OverpassURL, strings.NewReader(form.Encode()))
		if reqErr != nil {
			return nil, 0, 0, reqErr
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return c.do(req)
	})
	if err != nil {
		return Result{}, err
	}
	var parsed overpassResponse
	if len(strings.TrimSpace(string(body))) > 0 {
		if err := json.Unmarshal(body, &parsed); err != nil {
			return Result{}, fmt.Errorf("decode overpass response: %w", err)
		}
	}
	best, ok := pickPOI(parsed.Elements, lat, lon, float64(radius), civic, street)
	if !ok {
		return Result{}, nil
	}
	return resultFromTags(best.Tags), nil
}

func overpassQuery(lat, lon float64, radius int) string {
	return fmt.Sprintf(`[out:json][timeout:25];
(
  nwr(around:%d,%s,%s)[name][shop];
  nwr(around:%d,%s,%s)[name][office];
  nwr(around:%d,%s,%s)[name][amenity];
  nwr(around:%d,%s,%s)[name][craft];
);
out center tags;`,
		radius, formatCoord(lat), formatCoord(lon),
		radius, formatCoord(lat), formatCoord(lon),
		radius, formatCoord(lat), formatCoord(lon),
		radius, formatCoord(lat), formatCoord(lon),
	)
}

func formatCoord(v float64) string {
	return strconv.FormatFloat(v, 'f', 7, 64)
}

func pickPOI(elements []overpassElement, lat, lon, radius float64, civic, street string) (overpassElement, bool) {
	type cand struct {
		el        overpassElement
		dist      float64
		addrMatch bool
	}
	var matches []cand
	for _, el := range elements {
		tags := el.Tags
		if tags == nil {
			continue
		}
		if strings.TrimSpace(tags["name"]) == "" {
			continue
		}
		if !hasBusinessTag(tags) {
			continue
		}
		if amenity := strings.ToLower(strings.TrimSpace(tags["amenity"])); amenity != "" {
			if _, skip := skipAmenity[amenity]; skip {
				continue
			}
		}
		elat, elon, ok := elementCoord(el)
		if !ok {
			continue
		}
		d := haversineM(lat, lon, elat, elon)
		if d > radius {
			continue
		}
		matches = append(matches, cand{
			el:        el,
			dist:      d,
			addrMatch: addressMatch(tags, civic, street),
		})
	}
	if len(matches) == 0 {
		return overpassElement{}, false
	}
	best := matches[0]
	for _, m := range matches[1:] {
		if m.addrMatch != best.addrMatch {
			if m.addrMatch {
				best = m
			}
			continue
		}
		if m.dist < best.dist {
			best = m
		}
	}
	return best.el, true
}

func hasBusinessTag(tags map[string]string) bool {
	for _, key := range []string{"shop", "office", "amenity", "craft"} {
		if strings.TrimSpace(tags[key]) != "" {
			return true
		}
	}
	return false
}

func resultFromTags(tags map[string]string) Result {
	out := Result{
		BusinessName: strings.TrimSpace(tags["name"]),
		BusinessType: businessType(tags),
		Phone:        firstNonEmpty(tags["phone"], tags["contact:phone"]),
		Website:      firstNonEmpty(tags["website"], tags["contact:website"]),
	}
	out.Matched = out.BusinessName != ""
	return out
}

func businessType(tags map[string]string) string {
	for _, key := range []string{"shop", "office", "amenity", "craft"} {
		if v := strings.TrimSpace(tags[key]); v != "" {
			return key + "=" + v
		}
	}
	return ""
}

func addressMatch(tags map[string]string, civic, street string) bool {
	if !houseNumberMatch(tags["addr:housenumber"], civic) {
		return false
	}
	got := normalizeStreet(tags["addr:street"])
	want := normalizeStreet(street)
	if got == "" || want == "" {
		return false
	}
	return got == want || strings.Contains(got, want) || strings.Contains(want, got)
}

func normalizeStreet(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return ""
	}
	repl := strings.NewReplacer(
		"street", "st",
		"avenue", "ave",
		"boulevard", "blvd",
		"drive", "dr",
		"road", "rd",
		"place", "pl",
		"crescent", "cres",
		"southeast", "se",
		"southwest", "sw",
		"northeast", "ne",
		"northwest", "nw",
		"north", "n",
		"south", "s",
		"east", "e",
		"west", "w",
	)
	s = repl.Replace(s)
	var b strings.Builder
	prevSpace := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			prevSpace = false
			continue
		}
		if !prevSpace {
			b.WriteByte(' ')
			prevSpace = true
		}
	}
	fields := strings.Fields(b.String())
	// Move trailing directional to the front so "marine dr se" ~= "se marine dr".
	if len(fields) >= 2 {
		last := fields[len(fields)-1]
		if last == "n" || last == "s" || last == "e" || last == "w" || last == "ne" || last == "nw" || last == "se" || last == "sw" {
			fields = append([]string{last}, fields[:len(fields)-1]...)
		}
	}
	return strings.Join(fields, " ")
}

func elementCoord(el overpassElement) (float64, float64, bool) {
	if el.Lat != 0 || el.Lon != 0 {
		return el.Lat, el.Lon, true
	}
	if el.Center != nil {
		return el.Center.Lat, el.Center.Lon, true
	}
	return 0, 0, false
}

func haversineM(lat1, lon1, lat2, lon2 float64) float64 {
	const earth = 6371000.0
	p1 := lat1 * math.Pi / 180
	p2 := lat2 * math.Pi / 180
	dphi := (lat2 - lat1) * math.Pi / 180
	dl := (lon2 - lon1) * math.Pi / 180
	a := math.Sin(dphi/2)*math.Sin(dphi/2) + math.Cos(p1)*math.Cos(p2)*math.Sin(dl/2)*math.Sin(dl/2)
	return 2 * earth * math.Asin(math.Sqrt(a))
}
