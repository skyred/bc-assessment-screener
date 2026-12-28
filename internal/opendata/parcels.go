package opendata

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strings"
)

type ParcelAreas map[string]float64

type geomJSON struct {
	Type        string          `json:"type"`
	Coordinates json.RawMessage `json:"coordinates"`
}

func LoadParcelAreas(csvPath, dataURL string) (ParcelAreas, error) {
	rc, err := openSource(csvPath, dataURL)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return ParseParcelAreas(rc)
}

func ParseParcelAreas(r io.Reader) (ParcelAreas, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	text := strings.TrimPrefix(string(data), "\ufeff")
	delim := detectDelimiter(text)
	cr := csv.NewReader(strings.NewReader(text))
	cr.Comma = delim
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true

	header, err := cr.Read()
	if err != nil {
		return nil, fmt.Errorf("parcel CSV header: %w", err)
	}
	idx := indexHeader(header)
	taxIdx, okTax := idx["tax_coord"]
	geomIdx, okGeom := idx["geom"]
	if !okTax || !okGeom {
		return nil, fmt.Errorf("parcel CSV missing tax_coord or geom")
	}

	out := make(ParcelAreas)
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if taxIdx >= len(rec) || geomIdx >= len(rec) {
			continue
		}
		coord := strings.TrimSpace(rec[taxIdx])
		geom := strings.TrimSpace(rec[geomIdx])
		if coord == "" || geom == "" {
			continue
		}
		area, err := GeoJSONAreaSqFt(geom)
		if err != nil || area <= 0 {
			continue
		}
		out[coord] = area
	}
	return out, nil
}

func GeoJSONAreaSqFt(geom string) (float64, error) {
	var g geomJSON
	if err := json.Unmarshal([]byte(geom), &g); err != nil {
		return 0, err
	}
	switch strings.ToLower(g.Type) {
	case "polygon":
		var rings [][][]float64
		if err := json.Unmarshal(g.Coordinates, &rings); err != nil {
			return 0, err
		}
		return polygonAreaSqFt(rings), nil
	case "multipolygon":
		var polys [][][][]float64
		if err := json.Unmarshal(g.Coordinates, &polys); err != nil {
			return 0, err
		}
		var sum float64
		for _, rings := range polys {
			sum += polygonAreaSqFt(rings)
		}
		return sum, nil
	default:
		return 0, fmt.Errorf("unsupported geometry %s", g.Type)
	}
}

func polygonAreaSqFt(rings [][][]float64) float64 {
	if len(rings) == 0 {
		return 0
	}
	area := math.Abs(ringAreaSqM(rings[0]))
	for i := 1; i < len(rings); i++ {
		area -= math.Abs(ringAreaSqM(rings[i]))
	}
	if area < 0 {
		area = 0
	}
	return area * 10.76391041671
}

func ringAreaSqM(ring [][]float64) float64 {
	if len(ring) < 3 {
		return 0
	}
	var latSum float64
	var n int
	for _, pt := range ring {
		if len(pt) < 2 {
			continue
		}
		latSum += pt[1]
		n++
	}
	if n == 0 {
		return 0
	}
	lat0 := latSum / float64(n) * math.Pi / 180
	mPerDegLat := 111132.92 - 559.82*math.Cos(2*lat0) + 1.175*math.Cos(4*lat0)
	mPerDegLon := 111412.84*math.Cos(lat0) - 93.5*math.Cos(3*lat0)

	var sum float64
	for i := 0; i < len(ring)-1; i++ {
		if len(ring[i]) < 2 || len(ring[i+1]) < 2 {
			continue
		}
		x1 := ring[i][0] * mPerDegLon
		y1 := ring[i][1] * mPerDegLat
		x2 := ring[i+1][0] * mPerDegLon
		y2 := ring[i+1][1] * mPerDegLat
		sum += x1*y2 - x2*y1
	}
	return sum / 2
}
