// Package backup membuat cadangan database dengan pg_dump (format terkompresi -Fc).
package backup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"time"
)

const (
	KeepFiles = 7       // backup harian yang disimpan
	MaxTotal  = 1 << 30 // batas total ukuran semua backup (1 GB)
	MinFree   = 2 << 30 // backup dibatalkan bila sisa disk di bawah ini (2 GB)
)

var nameRe = regexp.MustCompile(`^awlr-\d{8}-\d{6}\.dump$`)

// ValidName mencegah unduhan berkas di luar folder backup.
func ValidName(name string) bool { return nameRe.MatchString(name) }

type File struct {
	Name    string
	Size    int64
	ModTime time.Time
}

// List mengembalikan berkas backup, terbaru dulu.
func List(dir string) ([]File, error) {
	ents, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []File
	for _, e := range ents {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() && ValidName(e.Name()) {
			out = append(out, File{e.Name(), info.Size(), info.ModTime()})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out, nil
}

// prune menghapus backup terlama di luar KeepFiles atau MaxTotal; yang terbaru selalu disimpan.
func prune(dir string, files []File) {
	var total int64
	for i, f := range files {
		total += f.Size
		if i > 0 && (i >= KeepFiles || total > MaxTotal) {
			_ = os.Remove(filepath.Join(dir, f.Name))
		}
	}
}

// Create menjalankan pg_dump ke dir lalu merapikan backup lama. Mengembalikan nama berkas.
func Create(ctx context.Context, dbURL, dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	files, err := List(dir)
	if err != nil {
		return "", err
	}
	need := int64(MinFree)
	if len(files) > 0 && 3*files[0].Size > need {
		need = 3 * files[0].Size
	}
	if free, err := freeBytes(dir); err == nil && free < need {
		return "", fmt.Errorf("sisa disk %d MB, butuh minimal %d MB; backup dibatalkan", free>>20, need>>20)
	}

	// Password lewat PGPASSWORD agar tidak terlihat di daftar proses.
	u, err := url.Parse(dbURL)
	if err != nil {
		return "", fmt.Errorf("alamat database tidak valid: %w", err)
	}
	pass, _ := u.User.Password()
	u.User = url.User(u.User.Username())

	name := "awlr-" + time.Now().Format("20060102-150405") + ".dump"
	tmp := filepath.Join(dir, "."+name+".tmp")
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "pg_dump", "--format=custom", "--no-owner", "--file="+tmp, "--dbname="+u.String())
	cmd.Env = append(os.Environ(), "PGPASSWORD="+pass)
	if out, err := cmd.CombinedOutput(); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("pg_dump gagal: %v %s", err, out)
	}
	if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if files, err := List(dir); err == nil {
		prune(dir, files)
	}
	return name, nil
}

// Nightly membuat backup setiap hari pukul 01:00 waktu server sampai ctx selesai.
func Nightly(ctx context.Context, log *slog.Logger, dbURL, dir string) {
	for {
		now := time.Now()
		next := time.Date(now.Year(), now.Month(), now.Day(), 1, 0, 0, 0, now.Location())
		if !next.After(now) {
			next = next.AddDate(0, 0, 1)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(next)):
		}
		if name, err := Create(ctx, dbURL, dir); err != nil {
			log.Error("backup otomatis gagal", "err", err)
		} else {
			log.Info("backup otomatis dibuat", "file", name)
		}
	}
}
