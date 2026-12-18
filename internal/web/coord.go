package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Isian lokasi stasiun cukup satu kolom: koordinat atau link Google Maps.
var (
	reDataPin = regexp.MustCompile(`!3d(-?\d+(?:\.\d+)?)!4d(-?\d+(?:\.\d+)?)`)
	reAt      = regexp.MustCompile(`@(-?\d+(?:\.\d+)?),(-?\d+(?:\.\d+)?)`)
	reQuery   = regexp.MustCompile(`[?&](?:q|query|ll|destination|center|sll)=(?:loc:)?(-?\d+(?:\.\d+)?)\s*,\s*(-?\d+(?:\.\d+)?)`)
	rePlain   = regexp.MustCompile(`^\(?\s*(-?\d+(?:\.\d+)?)\s*[,;]?\s+(-?\d+(?:\.\d+)?)\s*\)?$|^\(?\s*(-?\d+(?:\.\d+)?)\s*[,;]\s*(-?\d+(?:\.\d+)?)\s*\)?$`)
	reComma   = regexp.MustCompile(`^(-?\d+,\d+)\s*[;\s]\s*(-?\d+,\d+)$`)
	reDMS     = regexp.MustCompile(`(\d+(?:\.\d+)?)°\s*(?:(\d+(?:\.\d+)?)['′]\s*)?(?:(\d+(?:\.\d+)?)(?:"|″|'')?\s*)?([NSUnsu])\s*,?\s*(\d+(?:\.\d+)?)°\s*(?:(\d+(?:\.\d+)?)['′]\s*)?(?:(\d+(?:\.\d+)?)(?:"|″|'')?\s*)?([EWTBewtb])`)
)

var errCoord = errors.New("Koordinat tidak terbaca. Tempel angka seperti -7.785600, 112.038300 atau link dari Google Maps.")

// shortMapHosts adalah link pendek Google Maps yang boleh dibuka server untuk membaca tujuannya.
var shortMapHosts = map[string]bool{"maps.app.goo.gl": true, "goo.gl": true, "g.co": true}

// parseCoordInput membaca koordinat dari teks bebas (angka, derajat-menit-detik, atau link Google Maps).
func parseCoordInput(ctx context.Context, in string) (lat, lng float64, err error) {
	in = strings.TrimSpace(in)
	if in == "" {
		return 0, 0, errors.New("Titik koordinat wajib diisi.")
	}
	if u, e := url.Parse(in); e == nil && u.Host != "" && shortMapHosts[strings.ToLower(u.Host)] {
		final, e := resolveShortLink(ctx, in)
		if e != nil {
			return 0, 0, errors.New("Link pendek Google Maps tidak bisa dibuka dari server. Salin koordinatnya saja (klik kanan titik di Google Maps, lalu klik angka koordinat).")
		}
		in = final
	}
	lat, lng, ok := matchCoord(in)
	if !ok {
		return 0, 0, errCoord
	}
	if lat < -90 || lat > 90 || lng < -180 || lng > 180 {
		return 0, 0, errors.New("Koordinat di luar jangkauan: latitude -90 s/d 90, longitude -180 s/d 180.")
	}
	return lat, lng, nil
}

func matchCoord(s string) (float64, float64, bool) {
	if dec, err := url.QueryUnescape(s); err == nil {
		s = dec
	}
	f := func(v string) float64 { n, _ := strconv.ParseFloat(strings.Replace(v, ",", ".", 1), 64); return n }
	for _, re := range []*regexp.Regexp{reDataPin, reAt, reQuery} {
		if m := re.FindStringSubmatch(s); m != nil {
			return f(m[1]), f(m[2]), true
		}
	}
	t := strings.TrimSpace(s)
	if m := rePlain.FindStringSubmatch(t); m != nil {
		if m[1] != "" {
			return f(m[1]), f(m[2]), true
		}
		return f(m[3]), f(m[4]), true
	}
	if m := reComma.FindStringSubmatch(t); m != nil {
		return f(m[1]), f(m[2]), true
	}
	if m := reDMS.FindStringSubmatch(t); m != nil {
		dms := func(d, mi, se, hemi string) float64 {
			v := f(d) + f(mi)/60 + f(se)/3600
			switch strings.ToUpper(hemi) {
			case "S", "W", "B": // B = Barat
				v = -v
			}
			return v
		}
		return dms(m[1], m[2], m[3], m[4]), dms(m[5], m[6], m[7], m[8]), true
	}
	return 0, 0, false
}

// resolveShortLink mengikuti pengalihan link pendek dan mengembalikan alamat akhirnya.
func resolveShortLink(ctx context.Context, link string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	last := link
	client := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
		last = req.URL.String()
		if _, _, ok := matchCoord(last); ok || len(via) >= 8 {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (AWLR Terraflow)")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	if _, _, ok := matchCoord(last); !ok {
		return "", errCoord
	}
	return last, nil
}
