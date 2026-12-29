package osm

import "testing"

func TestQueryAddressNormalizesVancouverRoll(t *testing.T) {
	cases := map[string]string{
		"400 MARINE DR SE V5X 4X2":  "400 Southeast Marine Drive, Vancouver, BC, Canada",
		"110 4TH AVE W V5Y 1G6":     "110 West 4th Avenue, Vancouver, BC, Canada",
		"555 HASTINGS ST W V6B 1M1": "555 West Hastings Street, Vancouver, BC, Canada",
		"750 PACIFIC BLVD V6B 5E7":  "750 Pacific Boulevard, Vancouver, BC, Canada",
		"400-234 3RD AVE W V5Y 0P3": "234 West 3rd Avenue, Vancouver, BC, Canada",
		"602-1133 HOMER ST V6B 0B1": "602 Homer Street, Vancouver, BC, Canada",
		"4186 4TH AVE W":            "4186 West 4th Avenue, Vancouver, BC, Canada",
	}
	for in, want := range cases {
		if got := QueryAddress(in); got != want {
			t.Errorf("QueryAddress(%q)=%q want %q", in, got, want)
		}
	}
}

func TestAlternateCivicForRanges(t *testing.T) {
	if got := alternateCivic("400-234"); got != "400" {
		t.Fatalf("unit-civic alternate %q", got)
	}
	if got := alternateCivic("602-1133"); got != "1133" {
		t.Fatalf("range alternate %q", got)
	}
	if got := alternateCivic("400"); got != "" {
		t.Fatalf("plain civic alternate %q", got)
	}
}
