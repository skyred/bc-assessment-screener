package osm

import (
	"strconv"
	"strings"
	"unicode"
)

var streetTypes = map[string]string{
	"ST": "Street", "STREET": "Street",
	"AVE": "Avenue", "AV": "Avenue", "AVENUE": "Avenue",
	"BLVD": "Boulevard", "BOULEVARD": "Boulevard",
	"DR": "Drive", "DRIVE": "Drive",
	"RD": "Road", "ROAD": "Road",
	"CRES": "Crescent", "CRESCENT": "Crescent",
	"PL": "Place", "PLACE": "Place",
	"HWY": "Highway", "HIGHWAY": "Highway",
	"WAY": "Way",
	"CRT": "Court", "CT": "Court", "COURT": "Court",
	"LANE": "Lane", "LN": "Lane",
	"TERR": "Terrace", "TERRACE": "Terrace",
	"PKWY": "Parkway", "PARKWAY": "Parkway",
	"SQ": "Square", "SQUARE": "Square",
	"WALK": "Walk",
	"MEWS": "Mews",
	"ROW":  "Row",
	"GATE": "Gate",
	"BAY":  "Bay",
	"DIV":  "Diversion",
	"CIR":  "Circle", "CIRCLE": "Circle",
	"CLOSE": "Close",
	"GROVE": "Grove",
	"HILL":  "Hill",
	"MALL":  "Mall",
	"TRAIL": "Trail",
	"WYND":  "Wynd",
}

var directions = map[string]string{
	"N": "North", "S": "South", "E": "East", "W": "West",
	"NE": "Northeast", "NW": "Northwest", "SE": "Southeast", "SW": "Southwest",
	"NORTH": "North", "SOUTH": "South", "EAST": "East", "WEST": "West",
}

// QueryAddress turns a Vancouver tax-roll address into a Nominatim query.
// Civic ranges that look like unit-civic (400-234) use the street number.
func QueryAddress(address string) string {
	civic, street := splitAddress(address)
	if civic == "" && street == "" {
		return ""
	}
	head := strings.TrimSpace(strings.Join([]string{civic, street}, " "))
	if head == "" {
		return ""
	}
	return head + ", Vancouver, BC, Canada"
}

func splitAddress(address string) (civic, street string) {
	fields := strings.Fields(strings.TrimSpace(address))
	if len(fields) == 0 {
		return "", ""
	}
	fields = stripPostal(fields)
	if len(fields) == 0 {
		return "", ""
	}
	civic = geocodeCivic(fields[0])
	if len(fields) == 1 {
		return civic, ""
	}
	return civic, expandStreet(fields[1:])
}

func stripPostal(fields []string) []string {
	if len(fields) >= 2 && isPostal(fields[len(fields)-2]+fields[len(fields)-1]) {
		return fields[:len(fields)-2]
	}
	if len(fields) >= 1 && isPostal(fields[len(fields)-1]) {
		return fields[:len(fields)-1]
	}
	return fields
}

func isPostal(s string) bool {
	s = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(s), " ", ""))
	if len(s) != 6 {
		return false
	}
	for i, r := range s {
		if i%2 == 0 {
			if r < 'A' || r > 'Z' {
				return false
			}
			continue
		}
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func geocodeCivic(token string) string {
	token = strings.TrimSpace(token)
	a, b, ok := splitRange(token)
	if !ok {
		return token
	}
	// Vancouver strata rolls often store unit-civic as high-low (400-234).
	// Civic ranges usually ascend (602-1133).
	if a > b {
		return strconv.Itoa(b)
	}
	return strconv.Itoa(a)
}

func alternateCivic(token string) string {
	a, b, ok := splitRange(strings.TrimSpace(token))
	if !ok {
		return ""
	}
	primary := geocodeCivic(token)
	other := strconv.Itoa(a)
	if primary == other {
		other = strconv.Itoa(b)
	}
	if other == primary {
		return ""
	}
	return other
}

func splitRange(token string) (int, int, bool) {
	left, right, ok := strings.Cut(token, "-")
	if !ok {
		return 0, 0, false
	}
	a, errA := strconv.Atoi(left)
	b, errB := strconv.Atoi(right)
	if errA != nil || errB != nil {
		return 0, 0, false
	}
	return a, b, true
}

func expandStreet(fields []string) string {
	if len(fields) == 0 {
		return ""
	}
	upper := make([]string, len(fields))
	for i, f := range fields {
		upper[i] = strings.ToUpper(f)
	}
	dir := ""
	if d, ok := directions[upper[len(upper)-1]]; ok && len(upper) >= 2 {
		if _, isType := streetTypes[upper[len(upper)-2]]; isType {
			dir = d
			upper = upper[:len(upper)-1]
			fields = fields[:len(fields)-1]
		}
	}
	out := make([]string, 0, len(fields)+1)
	if dir != "" {
		out = append(out, dir)
	}
	for i, f := range fields {
		u := upper[i]
		if typ, ok := streetTypes[u]; ok && i == len(fields)-1 {
			out = append(out, typ)
			continue
		}
		out = append(out, prettyToken(f))
	}
	return strings.Join(out, " ")
}

func prettyToken(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	upper := strings.ToUpper(s)
	if ord := ordinal(upper); ord != "" {
		return ord
	}
	runes := []rune(strings.ToLower(s))
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

func ordinal(s string) string {
	if len(s) < 3 {
		return ""
	}
	suffix := s[len(s)-2:]
	num := s[:len(s)-2]
	if _, err := strconv.Atoi(num); err != nil {
		return ""
	}
	switch suffix {
	case "ST", "ND", "RD", "TH":
		return num + strings.ToLower(suffix)
	default:
		return ""
	}
}

func civicFromQuery(query string) string {
	fields := strings.Fields(query)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func streetFromQuery(query string) string {
	fields := strings.Fields(query)
	if len(fields) < 2 {
		return ""
	}
	// Drop trailing ", Vancouver, BC, Canada" tokens.
	end := len(fields)
	for i, f := range fields {
		if strings.EqualFold(strings.Trim(f, ","), "Vancouver") {
			end = i
			break
		}
	}
	if end <= 1 {
		return ""
	}
	return strings.Join(fields[1:end], " ")
}
