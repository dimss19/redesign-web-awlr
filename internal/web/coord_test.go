package web

import (
	"context"
	"math"
	"testing"
)

func TestParseCoordInput(t *testing.T) {
	cases := []struct {
		in       string
		lat, lng float64
	}{
		{"-7.7856, 112.0383", -7.7856, 112.0383},
		{"-7.7856 112.0383", -7.7856, 112.0383},
		{"(-7.7856, 112.0383)", -7.7856, 112.0383},
		{"-7,7856 112,0383", -7.7856, 112.0383},
		{"-7,7856; 112,0383", -7.7856, 112.0383},
		{`7°47'08.2"S 112°02'17.9"E`, -7.785611, 112.038306},
		{"https://www.google.com/maps/place/Kediri/@-7.8166,112.0115,15z/data=!3m1!4b1!4m6!3m5!1s0x0:0x0!8m2!3d-7.7856!4d112.0383", -7.7856, 112.0383},
		{"https://www.google.com/maps/@-7.8166,112.0115,15z", -7.8166, 112.0115},
		{"https://maps.google.com/?q=-7.7856,112.0383", -7.7856, 112.0383},
		{"https://www.google.com/maps/search/?api=1&query=-7.7856%2C112.0383", -7.7856, 112.0383},
	}
	for _, c := range cases {
		lat, lng, err := parseCoordInput(context.Background(), c.in)
		if err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		if math.Abs(lat-c.lat) > 1e-5 || math.Abs(lng-c.lng) > 1e-5 {
			t.Errorf("%q: dapat %v,%v ingin %v,%v", c.in, lat, lng, c.lat, c.lng)
		}
	}
	for _, bad := range []string{"", "kediri", "200, 300", "https://example.com/x"} {
		if _, _, err := parseCoordInput(context.Background(), bad); err == nil {
			t.Errorf("%q seharusnya ditolak", bad)
		}
	}
}
