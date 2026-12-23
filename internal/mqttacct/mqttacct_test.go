package mqttacct

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setup(t *testing.T) *Files {
	d := t.TempDir()
	f := &Files{Passwd: filepath.Join(d, "p"), ACL: filepath.Join(d, "a")}
	os.WriteFile(f.Passwd, []byte("awlr-server:$7$101$x$y\nsim-kdr01:$7$101$a$b\n"), 0o600)
	os.WriteFile(f.ACL, []byte("user awlr-server\ntopic readwrite awlr/v1/#\n\nuser sim-kdr01\ntopic readwrite awlr/v1/AWLR-KDR-01/#\n"), 0o600)
	return f
}

func TestHashFormat(t *testing.T) {
	salt := []byte("0123456789ab")
	h, _ := hashWith("rahasia", salt)
	if !strings.HasPrefix(h, "$7$101$"+base64.StdEncoding.EncodeToString(salt)+"$") || len(strings.Split(h, "$")[4]) != 88 {
		t.Fatalf("format hash salah: %s", h)
	}
}

func TestSaveDelete(t *testing.T) {
	f := setup(t)
	if err := f.Save("sim-kdr02", "awlr/v1/AWLR-KDR-02", "pw1"); err != nil {
		t.Fatal(err)
	}
	if err := f.Save("Bad User", "x", "x"); err != ErrBadUser {
		t.Fatalf("nama: %v", err)
	}
	if err := f.Save("belum-ada", "x", ""); err != ErrNotFound {
		t.Fatalf("akun baru tanpa password: %v", err)
	}
	// ganti awalan topik tanpa menyentuh hash
	for _, a := range [][2]string{{"awlr-server", "baru"}, {"sim-kdr01", "baru/AWLR-KDR-01"}} {
		if err := f.Save(a[0], a[1], ""); err != nil {
			t.Fatal(err)
		}
	}
	acl, _ := os.ReadFile(f.ACL)
	for _, want := range []string{"user awlr-server\ntopic readwrite baru/#\n", "user sim-kdr01\ntopic readwrite baru/AWLR-KDR-01/#\n", "user sim-kdr02\ntopic readwrite awlr/v1/AWLR-KDR-02/#\n"} {
		if !strings.Contains(string(acl), want) {
			t.Fatalf("ACL tidak berisi %q:\n%s", want, acl)
		}
	}
	p, _ := os.ReadFile(f.Passwd)
	if !strings.Contains(string(p), "sim-kdr01:$7$101$a$b\n") || !strings.Contains(string(p), "awlr-server:$7$101$x$y\n") {
		t.Fatalf("hash lama berubah:\n%s", p)
	}
	if err := f.Delete("sim-kdr02"); err != nil {
		t.Fatal(err)
	}
	if err := f.Delete("sim-kdr02"); err != ErrNotFound {
		t.Fatalf("hapus dua kali: %v", err)
	}
	if acl, _ := os.ReadFile(f.ACL); strings.Contains(string(acl), "sim-kdr02") {
		t.Fatalf("akun terhapus masih di ACL:\n%s", acl)
	}
}
