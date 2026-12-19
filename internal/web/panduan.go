package web

import (
	"html/template"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// Panduan fitur penting untuk operator. Satu sumber: dipakai tombol "?" di halaman
// ({{help "kunci"}}) dan oleh bot (kata kunci di K).
type panduan struct {
	Title string
	Where string   // letak menu; hanya untuk jawaban bot, karena di halaman sudah jelas
	K     []string // kata kunci untuk bot
	Steps []string // langkah di halaman itu sendiri, singkat
}

var panduanList = map[string]panduan{
	"grafik": {"Grafik & Riwayat", "Monitoring › pilih stasiun › Grafik & Riwayat",
		[]string{"grafik", "chart", "riwayat", "histori", "tabel data", "data lama"}, []string{
			"Pilih rentang di atas grafik (6 jam sampai 30 hari) atau tentukan tanggal sendiri.",
			"Arahkan kursor ke grafik untuk melihat tinggi air pada jam tertentu.",
			"Angka lengkapnya ada di Tabel Riwayat di bawah grafik.",
		}},
	"unduh": {"Unduh Laporan", "Monitoring › pilih stasiun › tombol Unduh Laporan",
		[]string{"unduh", "download", "ekspor", "export", "pdf", "excel", "xlsx", "csv", "cetak laporan"}, []string{
			"Pilih format: PDF untuk dicetak, Excel atau CSV untuk diolah.",
			"Pilih periode, misalnya harian atau bulanan.",
			"Klik Unduh. Kop dan tanda tangan mengikuti Pengaturan Laporan.",
		}},
	"laporan": {"Format Laporan", "avatar di kanan atas › Pengaturan Laporan",
		[]string{"format laporan", "ubah laporan", "kop", "tanda tangan", "pengesahan", "kertas", "judul laporan", "logo laporan", "kaki halaman"}, []string{
			"Ubah kop, isi, dan kolom tanda tangan sesuai kebutuhan instansi.",
			"Klik Lihat Pratinjau PDF untuk mengecek hasilnya.",
			"Klik Simpan Format. Laporan berikutnya memakai format ini.",
			"Ingin kembali seperti semula? Klik Pakai format bawaan.",
		}},
	"pintu": {"Pintu Air", "Monitoring › stasiun pintu air › Pintu Air",
		[]string{"pintu air", "buka pintu", "tutup pintu", "gerakkan pintu", "kendali pintu", "atur bukaan", "perintah pintu", "stop pintu"}, []string{
			"Pilih mode Manual. Saat Otomatis, pintu diatur sendiri oleh alat.",
			"Klik Buka, Tutup, atau Stop, atau isi bukaan (%) lalu Atur bukaan.",
			"Hasilnya muncul di Riwayat Perintah. Bila ditolak, alasannya ikut tertulis.",
			"Ada tanda terkunci? Pengaman alat sedang aktif, cek kondisi di lapangan.",
		}},
	"otomatis": {"Aturan Otomatis", "Monitoring › stasiun pintu air › Pintu Air › Aturan Buka-Tutup Otomatis",
		[]string{"aturan otomatis", "aturan buka", "setpoint"}, []string{
			"Isi tinggi air untuk membuka dan menutup pintu. Batas buka harus lebih tinggi dari batas tutup.",
			"Isi bukaan terkecil dan terbesar yang diizinkan.",
			"Klik Simpan Aturan. Aturan hanya berjalan saat mode Otomatis.",
		}},
	"kalibrasi": {"Kalibrasi Sensor", "Monitoring › pilih stasiun › Kalibrasi Sensor",
		[]string{"kalibrasi", "papan duga", "elevasi salah", "elevasi beda"}, []string{
			"Siapkan bacaan papan duga di lokasi pada saat yang sama.",
			"Isi tinggi sensor ke dasar saluran.",
			"Masih beda dengan papan duga? Isi selisihnya di Koreksi elevasi.",
			"Simpan bila pratinjau sudah sama. Data lama tidak ikut berubah.",
		}},
	"alarm": {"Alarm", "menu Alarm",
		[]string{"alarm", "peringatan", "notifikasi"}, []string{
			"Daftar ini berisi kejadian yang masih berlangsung, seperti air melewati batas atau alat offline.",
			"Saring per stasiun dengan pilihan di atas.",
			"Alarm hilang sendiri setelah kondisi kembali normal.",
		}},
	"identitas": {"Logo & Nama Instansi", "avatar di kanan atas › Pengaturan › Identitas",
		[]string{"logo", "nama instansi", "identitas", "ganti logo"}, []string{
			"Unggah logo dan isi nama instansi.",
			"Cek tampilannya di pratinjau, lalu klik Simpan Identitas.",
			"Logo dipakai di header dan laporan Anda.",
		}},
	"password": {"Ganti Password", "avatar di kanan atas › Akun Saya",
		[]string{"password", "kata sandi", "sandi"}, []string{
			"Isi password saat ini, lalu password baru (minimal 8 karakter) dua kali.",
			"Klik Ganti Password. Perangkat lain yang masih masuk akan otomatis keluar.",
		}},
}

func (p panduan) text() string {
	var b strings.Builder
	b.WriteString(p.Title + " (" + p.Where + "):")
	for i, s := range p.Steps {
		b.WriteString("\n" + strconv.Itoa(i+1) + ". " + s)
	}
	return b.String()
}

// help: tombol "?" dengan kotak panduan. Kunci tak dikenal = kosong (tidak merusak halaman).
func help(key string) template.HTML {
	p, ok := panduanList[key]
	if !ok {
		return ""
	}
	esc := template.HTMLEscapeString
	var b strings.Builder
	b.WriteString(`<span class="help-wrap"><button type="button" class="help-btn" aria-expanded="false" aria-label="Panduan ` + esc(p.Title) + `" title="Panduan">?</button>`)
	b.WriteString(`<span class="help-pop" role="dialog" aria-label="Panduan ` + esc(p.Title) + `" hidden><strong>` + esc(p.Title) + `</strong><ol>`)
	for _, s := range p.Steps {
		b.WriteString("<li>" + esc(s) + "</li>")
	}
	b.WriteString(`</ol><button type="button" class="help-ask" data-ask="cara ` + esc(strings.ToLower(p.Title)) + `">Tanya TerraAI</button></span></span>`)
	return template.HTML(b.String())
}

func init() {
	// Panduan juga menjadi jawaban bot untuk pertanyaan "cara ...".
	for _, k := range slices.Sorted(maps.Keys(panduanList)) { // urutan tetap
		p := panduanList[k]
		botFAQ = append(botFAQ, botQA{K: p.K, A: p.text()})
	}
}
