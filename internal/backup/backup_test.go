package backup

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidName(t *testing.T) {
	for name, want := range map[string]bool{
		"awlr-20261219-010000.dump":      true,
		"../etc/passwd":                  false,
		"awlr-20261219-010000.dump/../x": false,
		".awlr-20261219-010000.dump.tmp": false,
	} {
		if ValidName(name) != want {
			t.Errorf("ValidName(%q) != %v", name, want)
		}
	}
}

func TestPruneKeepsNewestWithinLimits(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, size int) {
		if err := os.WriteFile(filepath.Join(dir, name), make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for d := 10; d <= 19; d++ { // 10 backup
		write("awlr-202612"+string(rune('0'+d/10))+string(rune('0'+d%10))+"-010000.dump", 10)
	}
	write("lain.txt", 10) // bukan backup: tidak boleh disentuh
	files, _ := List(dir)
	prune(dir, files)
	files, _ = List(dir)
	if len(files) != KeepFiles || files[0].Name != "awlr-20261219-010000.dump" {
		t.Fatalf("sisa %d, terbaru %v", len(files), files)
	}
	if _, err := os.Stat(filepath.Join(dir, "lain.txt")); err != nil {
		t.Fatal("berkas lain ikut terhapus")
	}
	// Batas total: backup terbaru tetap disimpan walau melebihi MaxTotal sendirian.
	big := []File{{Name: "awlr-20261220-010000.dump", Size: MaxTotal + 1}, files[0]}
	write(big[0].Name, 1)
	prune(dir, big)
	if _, err := os.Stat(filepath.Join(dir, big[0].Name)); err != nil {
		t.Fatal("backup terbaru terhapus")
	}
	if _, err := os.Stat(filepath.Join(dir, files[0].Name)); err == nil {
		t.Fatal("backup lama di atas batas total seharusnya terhapus")
	}
}
