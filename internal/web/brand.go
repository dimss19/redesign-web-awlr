package web

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Identitas operator (nama aplikasi + logo).
// Disimpan di tabel config agar satu aplikasi bisa dipakai untuk banyak proyek.

const (
	keyBrandName     = "brand_name"
	keyBrandTagline  = "brand_tagline"
	keyBrandLogo     = "brand_logo"      // base64
	keyBrandLogoType = "brand_logo_type" // image/png | image/jpeg
	keyBrandLogoMode = "brand_logo_mode" // mono | color
	keyBrandLogoV    = "brand_logo_v"

	maxLogoBytes = 1 << 20
)

// Brand ditampilkan di header, halaman login, tab browser, dan laporan unduhan.
type Brand struct {
	Name     string
	Tagline  string
	LogoMode string // mono: satu warna, ikut tema; color: warna asli
	LogoV    string
	Custom   bool  // logo diunggah (bukan bawaan)
	OwnLogo  bool  // logo milik operator sendiri
	UserID   int64 // >0 bila identitas milik operator tertentu

	logo     []byte
	logoType string
}

// Head dan Tail memecah nama untuk diberi dua warna di header: "AWLR" + "Terraflow".
func (b Brand) Head() string {
	if i := strings.IndexByte(b.Name, ' '); i > 0 {
		return b.Name[:i]
	}
	return b.Name
}
func (b Brand) Tail() string {
	if i := strings.IndexByte(b.Name, ' '); i > 0 {
		return b.Name[i+1:]
	}
	return ""
}
func (b Brand) LogoURL() string {
	if b.UserID > 0 {
		return "/brand/logo?u=" + strconv.FormatInt(b.UserID, 10) + "&v=" + b.LogoV
	}
	return "/brand/logo?v=" + b.LogoV
}
func (b Brand) FaviconURL() string {
	return strings.Replace(b.LogoURL(), "/brand/logo", "/brand/favicon", 1)
}
func (b Brand) IsMono() bool { return b.LogoMode != "color" }

type brandCache struct {
	mu     sync.RWMutex
	loaded bool
	brand  Brand
	users  map[int64]*Brand // nil = operator tanpa identitas sendiri
}

func defaultLogo() []byte {
	b, _ := staticFS.ReadFile("static/img/terraflow-logo.png")
	return b
}

func (s *Server) loadBrand(ctx context.Context) {
	cfg, err := s.Store.GetConfig(ctx)
	if err != nil {
		cfg = map[string]string{}
	}
	b := Brand{Name: "AWLR Terraflow", Tagline: "Pemantauan muka air", LogoMode: "mono", LogoV: "0", logoType: "image/png"}
	if v := strings.TrimSpace(cfg[keyBrandName]); v != "" {
		b.Name = v
	}
	if v, ok := cfg[keyBrandTagline]; ok {
		b.Tagline = v
	}
	if v := cfg[keyBrandLogo]; v != "" {
		if raw, err := base64.StdEncoding.DecodeString(v); err == nil {
			b.logo, b.Custom = raw, true
			if t := cfg[keyBrandLogoType]; t != "" {
				b.logoType = t
			}
			if m := cfg[keyBrandLogoMode]; m == "color" {
				b.LogoMode = "color"
			}
		}
	}
	if !b.Custom {
		b.logo = defaultLogo()
	}
	if v := cfg[keyBrandLogoV]; v != "" {
		b.LogoV = v
	}
	s.brand.mu.Lock()
	s.brand.brand, s.brand.loaded = b, true
	s.brand.users = map[int64]*Brand{}
	s.brand.mu.Unlock()
}

func (s *Server) Brand(ctx context.Context) Brand {
	s.brand.mu.RLock()
	ok := s.brand.loaded
	b := s.brand.brand
	s.brand.mu.RUnlock()
	if !ok {
		s.loadBrand(ctx)
		return s.Brand(ctx)
	}
	return b
}

// brandOfUser: identitas operator (logo/nama instansi sendiri), jatuh ke identitas bawaan.
func (s *Server) brandOfUser(ctx context.Context, userID int64) Brand {
	def := s.Brand(ctx)
	if userID <= 0 {
		return def
	}
	s.brand.mu.RLock()
	ub, ok := s.brand.users[userID]
	s.brand.mu.RUnlock()
	if !ok {
		ub = nil
		if r, err := s.Store.GetUserBrand(ctx, userID); err == nil && (r.OrgName != "" || len(r.Logo) > 0) {
			b := def
			b.UserID = userID
			b.LogoV = r.UpdatedAt.Format("060102150405")
			if r.OrgName != "" {
				b.Name = r.OrgName
			}
			if len(r.Logo) > 0 {
				b.logo, b.logoType, b.Custom, b.OwnLogo = r.Logo, r.LogoType, true, true
				b.LogoMode = "mono"
				if r.LogoMode == "color" {
					b.LogoMode = "color"
				}
			}
			ub = &b
		}
		s.brand.mu.Lock()
		s.brand.users[userID] = ub
		s.brand.mu.Unlock()
	}
	if ub == nil {
		return def
	}
	return *ub
}

func (s *Server) forgetUserBrand(userID int64) {
	s.brand.mu.Lock()
	delete(s.brand.users, userID)
	s.brand.mu.Unlock()
}

// brandFor: identitas yang dipakai untuk pengguna yang sedang masuk.
// Administrator dan halaman masuk memakai identitas bawaan.
func (s *Server) brandFor(r *http.Request) Brand {
	u := currentUser(r)
	if u == nil || u.IsAdmin() {
		return s.Brand(r.Context())
	}
	return s.brandOfUser(r.Context(), u.ID)
}

func brandParam(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.URL.Query().Get("u"), 10, 64)
	return id
}

// brandLogo melayani logo (tanpa login, dipakai juga di halaman masuk).
func (s *Server) brandLogo(w http.ResponseWriter, r *http.Request) {
	b := s.brandOfUser(r.Context(), brandParam(r))
	w.Header().Set("Content-Type", b.logoType)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	_, _ = w.Write(b.logo)
}

// brandFavicon: logo di dalam lingkaran agar terbaca di tab terang maupun gelap.
func (s *Server) brandFavicon(w http.ResponseWriter, r *http.Request) {
	b := s.brandOfUser(r.Context(), brandParam(r))
	img, _, err := image.Decode(bytes.NewReader(b.logo))
	if err != nil {
		w.Header().Set("Content-Type", b.logoType)
		_, _ = w.Write(b.logo)
		return
	}
	var bg color.NRGBA
	if b.IsMono() {
		img = tint(img, color.NRGBA{255, 255, 255, 255})
		bg = color.NRGBA{15, 61, 140, 255}
	} else {
		bg = color.NRGBA{255, 255, 255, 255}
	}
	sz := img.Bounds().Size()
	side := sz.X
	if sz.Y > side {
		side = sz.Y
	}
	canvas := side * 140 / 100
	out := image.NewNRGBA(image.Rect(0, 0, canvas, canvas))
	c := float64(canvas) / 2
	for y := 0; y < canvas; y++ {
		for x := 0; x < canvas; x++ {
			dx, dy := float64(x)+0.5-c, float64(y)+0.5-c
			d := c - sqrt(dx*dx+dy*dy)
			if d >= 1 {
				out.SetNRGBA(x, y, bg)
			} else if d > 0 {
				p := bg
				p.A = uint8(float64(bg.A) * d)
				out.SetNRGBA(x, y, p)
			}
		}
	}
	off := image.Pt((canvas-sz.X)/2, (canvas-sz.Y)/2)
	draw.Draw(out, img.Bounds().Sub(img.Bounds().Min).Add(off), img, img.Bounds().Min, draw.Over)
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	_ = png.Encode(w, out)
}

func sqrt(f float64) float64 {
	if f <= 0 {
		return 0
	}
	z := f
	for i := 0; i < 30; i++ {
		z = (z + f/z) / 2
	}
	return z
}

// tint mewarnai ulang logo satu warna, transparansi tetap.
func tint(img image.Image, c color.NRGBA) *image.NRGBA {
	bnd := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, bnd.Dx(), bnd.Dy()))
	for y := bnd.Min.Y; y < bnd.Max.Y; y++ {
		for x := bnd.Min.X; x < bnd.Max.X; x++ {
			_, _, _, a := img.At(x, y).RGBA()
			p := c
			p.A = uint8(uint32(c.A) * (a >> 8) / 255)
			out.SetNRGBA(x-bnd.Min.X, y-bnd.Min.Y, p)
		}
	}
	return out
}

// logoForPrint mengembalikan PNG logo yang siap dicetak di atas kertas putih.
func logoForPrint(b Brand) ([]byte, string) {
	if !b.IsMono() {
		if b.logoType == "image/jpeg" {
			return b.logo, "JPG"
		}
		return b.logo, "PNG"
	}
	img, _, err := image.Decode(bytes.NewReader(b.logo))
	if err != nil {
		return nil, ""
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, tint(img, color.NRGBA{10, 35, 83, 255})); err != nil {
		return nil, ""
	}
	return buf.Bytes(), "PNG"
}

// readLogo membaca file logo dari form. ok=false dengan pesan bila file tidak valid;
// data nil bila tidak ada file yang dipilih.
func readLogo(r *http.Request, field string) (data []byte, ct string, msg string) {
	f, hdr, err := r.FormFile(field)
	if err != nil {
		return nil, "", ""
	}
	defer f.Close()
	buf := new(bytes.Buffer)
	if _, err := buf.ReadFrom(f); err != nil || buf.Len() == 0 || hdr.Size > maxLogoBytes {
		return nil, "", "Logo gagal dibaca. Gunakan file PNG atau JPG maksimal 1 MB."
	}
	ct = http.DetectContentType(buf.Bytes())
	if ct != "image/png" && ct != "image/jpeg" {
		return nil, "", "Format logo harus PNG atau JPG. PNG dengan latar transparan paling bagus."
	}
	if _, _, err := image.DecodeConfig(bytes.NewReader(buf.Bytes())); err != nil {
		return nil, "", "File logo rusak atau tidak bisa dibuka."
	}
	return buf.Bytes(), ct, ""
}

// ---- Simpan dari halaman Pengaturan ----

// settingsBrand: Administrator mengubah identitas bawaan; operator mengubah identitasnya sendiri.
func (s *Server) settingsBrand(w http.ResponseWriter, r *http.Request) {
	const back = "/pengaturan?bagian=identitas"
	r.Body = http.MaxBytesReader(w, r.Body, maxLogoBytes+64<<10)
	if err := r.ParseMultipartForm(maxLogoBytes + 32<<10); err != nil {
		redirectFlashErr(w, r, back, "Ukuran logo maksimal 1 MB.")
		return
	}
	u := currentUser(r)
	name := strings.TrimSpace(r.PostFormValue("brand_name"))
	if (u.IsAdmin() && name == "") || len(name) > 60 {
		redirectFlashErr(w, r, back, "Nama wajib diisi, maksimal 60 karakter.")
		return
	}
	mode := "mono"
	if r.PostFormValue("brand_logo_mode") == "color" {
		mode = "color"
	}
	logo, ct, msg := readLogo(r, "brand_logo")
	if msg != "" {
		redirectFlashErr(w, r, back, msg)
		return
	}
	reset := r.PostFormValue("brand_logo_reset") == "1"
	detail := map[string]any{"nama": name, "logo": "tetap"}
	switch {
	case reset:
		detail["logo"] = "kembali ke bawaan"
	case logo != nil:
		detail["logo"] = "diganti"
	}
	if !u.IsAdmin() {
		if err := s.Store.SetUserBrand(r.Context(), u.ID, name, mode, logo, ct, reset); err != nil {
			s.serverError(w, r, err)
			return
		}
		s.forgetUserBrand(u.ID)
		detail["pemilik"] = "operator"
		s.audit(r, "ubah_identitas", "user", u.Username, detail)
		redirectFlash(w, r, back, "Identitas Anda tersimpan. Logo dan nama baru langsung dipakai di header dan laporan.")
		return
	}
	tag := strings.TrimSpace(r.PostFormValue("brand_tagline"))
	if len(tag) > 80 {
		tag = tag[:80]
	}
	kv := map[string]string{keyBrandName: name, keyBrandTagline: tag, keyBrandLogoMode: mode,
		keyBrandLogoV: time.Now().Format("060102150405")}
	if reset {
		kv[keyBrandLogo], kv[keyBrandLogoType], kv[keyBrandLogoMode] = "", "", "mono"
	} else if logo != nil {
		kv[keyBrandLogo], kv[keyBrandLogoType] = base64.StdEncoding.EncodeToString(logo), ct
	}
	if err := s.Store.SetConfig(r.Context(), kv); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.loadBrand(r.Context())
	s.audit(r, "ubah_identitas", "config", "", detail)
	redirectFlash(w, r, back, "Identitas tersimpan. Logo dan nama baru langsung dipakai di semua halaman dan laporan.")
}
