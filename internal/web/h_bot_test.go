package web

import (
	"strings"
	"testing"

	"awlr/internal/core"
)

func TestBotFindStations(t *testing.T) {
	views := []core.StationView{{Code: "AWLR-KDR-01", Name: "Bendung Satu"}, {Code: "AWLR-KDR-10", Name: "Pos Sepuluh"}}
	cases := map[string][]string{
		"muka air kdr 1":         {"AWLR-KDR-01"},
		"status AWLR-KDR-01?":    {"AWLR-KDR-01"},
		"kdr10 baterai":          {"AWLR-KDR-10"},
		"bagaimana bendung satu": {"AWLR-KDR-01"},
		"alarm aktif":            nil,
	}
	for q, want := range cases {
		got := botFindStations(botNorm(q), views)
		if len(got) != len(want) {
			t.Fatalf("%q: dapat %d stasiun, mau %d", q, len(got), len(want))
		}
		for i := range want {
			if got[i].Code != want[i] {
				t.Fatalf("%q: dapat %s, mau %s", q, got[i].Code, want[i])
			}
		}
	}
}

func TestBotFAQ(t *testing.T) {
	for q, want := range map[string]string{
		"apa itu siaga":                    "Siaga =",
		"cara ganti password":              "Ganti Password (",
		"bagaimana cara unduh laporan pdf": "Unduh Laporan (",
		"apa itu mode otomatis":            "Mode Otomatis",
	} {
		qa, score := botFAQMatch(botNorm(q))
		if score == 0 || len(qa.A) < len(want) || qa.A[:len(want)] != want {
			t.Fatalf("%q: jawaban %q", q, qa.A)
		}
	}
	if has(botNorm("mode otomatis"), " mati ") {
		t.Fatal("'otomatis' tidak boleh cocok dengan 'mati'")
	}
}

func TestLLMClean(t *testing.T) {
	for in, want := range map[string]string{
		"statistik AWLR-KDR-01":                   "statistik AWLR-KDR-01",
		"<think>hmm</think>\n`pintu AWLR-KDR-03`": "pintu AWLR-KDR-03",
		"TIDAK.":                   "",
		"Baik.\n\"alarm aktif\"\n": "alarm aktif",
		strings.Repeat("x", 200):   "",
	} {
		if got := llmClean(in); got != want {
			t.Fatalf("%q: dapat %q, mau %q", in, got, want)
		}
	}
}

func TestLLMQuota(t *testing.T) {
	l := NewLLM("k", "m")
	for i := 0; i < llmDailyPerUser; i++ {
		if !l.take(1) {
			t.Fatal("jatah per user habis terlalu cepat")
		}
	}
	if l.take(1) {
		t.Fatal("jatah per user tidak dibatasi")
	}
	if NewLLM("", "m") != nil {
		t.Fatal("tanpa key harus nil")
	}
}

// Tombol "Tanya asisten" di setiap panduan harus dijawab bot dengan panduan yang sama.
func TestPanduanAsk(t *testing.T) {
	for k, p := range panduanList {
		qa, score := botFAQMatch(botNorm("cara " + strings.ToLower(p.Title)))
		if score == 0 || qa.A != p.text() {
			t.Fatalf("%s: bot menjawab %q", k, qa.A)
		}
		if h := string(help(k)); !strings.Contains(h, "help-btn") || strings.Contains(h, `"Buka pintu jika`) {
			t.Fatalf("%s: html panduan salah", k)
		}
	}
	if help("tidak-ada") != "" {
		t.Fatal("kunci tak dikenal harus kosong")
	}
}

func TestCodeParts(t *testing.T) {
	for code, want := range map[string][2]string{"AWLR-KDR-01": {"KDR", "01"}, "AWLR-SIMAN-123": {"SIMAN", "123"}, "SIMAN3": {"", ""}, "AWLR-KDR-1": {"", ""}} {
		if l, n := codeParts(code); l != want[0] || n != want[1] {
			t.Errorf("%s: %s %s", code, l, n)
		}
	}
}
