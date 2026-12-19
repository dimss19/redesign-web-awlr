package web

import "strings"

// botFAQ: tanya-jawab umum. Kata kunci cocok bila muncul di pertanyaan (sudah huruf kecil).
// Tambah entri baru cukup di sini.
type botQA struct {
	K []string // kata kunci; makin banyak yang cocok makin tinggi skornya
	A string
}

var botFAQ = []botQA{
	// --- Istilah ---
	{[]string{"awlr", "automatic water level"}, "AWLR (Automatic Water Level Recorder) adalah alat pencatat tinggi muka air otomatis. Sensor mengukur jarak ke permukaan air, lalu data dikirim ke web ini secara berkala lewat internet."},
	{[]string{"elevasi", "muka air", "tinggi muka air", "tma"}, "Elevasi muka air adalah tinggi permukaan air dari titik acuan (dasar saluran atau nol papan duga), dalam meter. Dihitung dari: tinggi sensor dikurangi jarak sensor ke air, ditambah koreksi kalibrasi."},
	{[]string{"jarak sensor", "jarak ke air", "distance"}, "Jarak sensor adalah jarak dari sensor (di atas air) ke permukaan air. Makin kecil jaraknya, makin tinggi airnya."},
	{[]string{"tinggi sensor", "pasang sensor"}, "Tinggi sensor adalah tinggi sensor dari titik acuan (dasar saluran). Diatur di bagian Kalibrasi Sensor pada halaman Monitoring stasiun."},
	{[]string{"koreksi", "offset"}, "Koreksi adalah angka tambahan (meter) untuk menyamakan hasil sensor dengan papan duga di lapangan. Diisi di Kalibrasi Sensor, ada pratinjau sebelum disimpan."},
	{[]string{"waspada"}, "Waspada = air sudah melewati ambang pertama. Perlu dipantau lebih sering."},
	{[]string{"siaga"}, "Siaga = air melewati ambang kedua. Bersiap melakukan tindakan sesuai prosedur."},
	{[]string{"awas"}, "Awas = air melewati ambang tertinggi. Kondisi berbahaya, segera lakukan tindakan darurat sesuai prosedur."},
	{[]string{"normal"}, "Normal = air di bawah semua ambang batas."},
	{[]string{"ambang", "threshold", "batas siaga", "batas waspada"}, "Ambang batas adalah tinggi air untuk status Waspada, Siaga, dan Awas. Diatur administrator di Kelola Stasiun > ubah stasiun. Ketik \"ambang batas <kode>\" untuk melihat nilainya."},
	{[]string{"online"}, "Online = stasiun mengirim data dalam batas waktu yang ditentukan (lihat Pengaturan > Koneksi MQTT, batas offline)."},
	{[]string{"offline", " mati ", "tidak kirim", "putus"}, "Offline = stasiun tidak mengirim data melewati batas waktu. Penyebab umum: sinyal hilang, baterai habis, alat mati, atau jam alat tidak sesuai. Cek baterai dan sinyal terakhir, lalu cek alat di lapangan."},
	{[]string{"baterai", " aki ", "tegangan"}, "Baterai ditampilkan dalam Volt. Untuk aki 12 V, di bawah sekitar 11,5 V sudah lemah dan perlu dicek panel surya / pengisian."},
	{[]string{"sinyal", "rssi"}, "Sinyal dalam persen. 60% ke atas kuat, 30-59% sedang, di bawah 30% lemah dan data bisa terlambat atau hilang."},
	{[]string{"mqtt", "broker"}, "MQTT adalah cara alat lapangan mengirim data ke server. Alat terhubung ke broker MQTT dengan sandi dan enkripsi TLS; server web membaca data dari broker yang sama."},
	{[]string{"plc"}, "PLC adalah pengendali di lapangan yang menggerakkan motor pintu dan memeriksa keamanan (interlock) sebelum pintu bergerak."},
	{[]string{"interlock", "pengaman", "terkunci"}, "Interlock adalah pengaman di alat. Bila terkunci, pintu tidak bisa digerakkan dari web. Contoh sebab: tombol darurat ditekan, motor gangguan, baterai lemah, atau pintu diatur dari panel lapangan. Ketik \"pintu <kode>\" untuk melihat alasannya."},
	{[]string{"mode otomatis", "otomatis", "auto"}, "Mode Otomatis: pintu membuka/menutup sendiri sesuai Aturan Buka-Tutup Otomatis (batas tinggi air dan batas bukaan). Saat Otomatis, perintah manual ditolak."},
	{[]string{"mode manual", "manual", "remote"}, "Mode Manual: pintu hanya bergerak bila operator memberi perintah dari web (Buka, Tutup, Stop, atau Atur bukaan)."},
	{[]string{"panel lapangan", "local", "lokal"}, "Manual di panel lapangan: pintu sedang dikendalikan petugas dari panel di lokasi. Perintah dari web ditolak sampai mode dikembalikan."},
	{[]string{"bukaan", "posisi pintu"}, "Bukaan pintu dalam persen: 0% tertutup rapat, 100% terbuka penuh. Batas bukaan paling kecil dan paling besar diatur per stasiun."},
	{[]string{"hulu", "hilir"}, "Hulu = sisi asal aliran air (sebelum pintu). Hilir = sisi setelah pintu, ke arah air mengalir."},

	// --- Cara pakai ---
	{[]string{"ditolak", "gagal", "tidak ada balasan", "timeout"}, "Perintah ditolak atau gagal biasanya karena: mode Otomatis/panel lapangan, pengaman terkunci, pintu sudah mentok, atau alat tidak membalas (sinyal). Ketik \"perintah terakhir <kode>\" untuk melihat alasannya."},
	{[]string{"zona waktu", "timezone", "wib", "wita", " wit ", "jam salah"}, "Zona waktu tampilan (WIB/WITA/WIT) diatur administrator per pengguna di menu Pengguna. Zona Anda terlihat di Akun Saya. Semua jam di web dan laporan mengikuti zona itu."},
	{[]string{"tambah pengguna", "user baru", "akun baru", "tambah user", "hak akses"}, "Tambah pengguna (khusus administrator): menu Pengguna > Tambah. Pilih peran, stasiun yang boleh dilihat, dan logo."},
	{[]string{"tambah stasiun", "stasiun baru", "hapus stasiun"}, "Kelola stasiun (khusus administrator): menu Kelola Stasiun. Di sana atur kode, nama, lokasi, jenis, ambang batas, dan batas bukaan pintu."},
	{[]string{"backup", "cadangan"}, "Backup database (khusus administrator): Pengaturan > Backup Database. Backup otomatis tiap hari pukul 01.00, disimpan 7 terakhir. Bisa buat dan unduh manual."},
	{[]string{"log aktivitas", "audit", "siapa yang"}, "Log Aktivitas (khusus administrator) mencatat siapa melakukan apa: masuk, perintah pintu, kalibrasi, ubah pengaturan, dan lainnya."},
	{[]string{"peta", " map "}, "Peta lokasi stasiun ada di halaman Beranda."},
	{[]string{"mode gelap", "dark", "tema"}, "Mode gelap/terang: klik ikon bulan/matahari di kanan atas."},
	{[]string{"keluar", "logout"}, "Keluar: klik avatar di kanan atas > Keluar."},
	{[]string{"lupa password"}, "Lupa password: hubungi administrator untuk mengatur ulang password Anda di menu Pengguna."},
	{[]string{"data tidak masuk", "data tidak muncul", "tidak update", "tidak berubah"}, "Data tidak masuk: cek apakah stasiun Online, cek sinyal dan baterai terakhir. Bila jam alat lapangan berbeda jauh dengan server, data bisa dianggap lama. Ketik \"stasiun offline\" untuk melihat daftarnya."},
	{[]string{"minus", "negatif"}, "Elevasi minus tidak ditampilkan (dianggap 0). Bila sering terjadi, cek kalibrasi tinggi sensor dan koreksi."},
	{[]string{"seberapa sering", "interval", "berapa menit", "frekuensi"}, "Alat mengirim data secara berkala sesuai pengaturan di alat (umumnya setiap beberapa detik sampai menit). Halaman web diperbarui langsung tanpa perlu dimuat ulang."},
	{[]string{"bot", "kamu siapa", "siapa kamu", "chatbot", "terraai", "terra ai"}, "Saya TerraAI, asisten data AWLR. Saya hanya membaca data stasiun yang boleh Anda lihat dan tidak bisa mengubah atau menggerakkan apa pun."},
}

func botFAQMatch(q string) (botQA, int) {
	var best botQA
	bestScore := 0
	for _, e := range botFAQ {
		score := 0
		for _, k := range e.K {
			if strings.Contains(q, k) {
				score += len(k) // kata kunci panjang lebih spesifik
			}
		}
		if score > bestScore {
			best, bestScore = e, score
		}
	}
	return best, bestScore
}

// botFAQAll: semua jawaban yang cocok (untuk "apa beda X dan Y").
func botFAQAll(q string) []string {
	var out []string
	for _, e := range botFAQ {
		for _, k := range e.K {
			if strings.Contains(q, k) {
				out = append(out, e.A)
				break
			}
		}
	}
	return out
}
