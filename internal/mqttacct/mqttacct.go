// Package mqttacct mengelola akun di broker mosquitto lewat password_file dan acl_file.
// File itulah sumber data broker; setelah ditulis, mosquitto dimuat ulang oleh unit systemd
// yang memantau file (deploy/mosquitto-awlr-reload.path).
package mqttacct

import (
	"bufio"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
)

// Account: user boleh baca/tulis Topic dan semua di bawahnya (Topic + "/#").
type Account struct {
	User  string
	Topic string // kosong = tidak boleh apa pun
}

type Files struct {
	Passwd, ACL string
	mu          sync.Mutex
}

var (
	userRe      = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{2,31}$`)
	ErrBadUser  = errors.New("nama user 3-32 huruf kecil, angka, - atau _, diawali huruf/angka")
	ErrNotFound = errors.New("akun tidak ditemukan")
)

func ValidUser(user string) bool { return userRe.MatchString(user) }

func (f *Files) list() ([]Account, *passwd, error) {
	pw, err := readPasswd(f.Passwd)
	if err != nil {
		return nil, nil, err
	}
	acl, err := os.ReadFile(f.ACL)
	if err != nil {
		return nil, nil, err
	}
	idx := map[string]int{}
	var out []Account
	cur := ""
	for _, l := range strings.Split(string(acl), "\n") {
		l = strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(l, "user "):
			cur = strings.TrimSpace(strings.TrimPrefix(l, "user "))
			if _, ok := idx[cur]; !ok {
				idx[cur] = len(out)
				out = append(out, Account{User: cur})
			}
		case strings.HasPrefix(l, "topic ") && cur != "":
			t := strings.Fields(l)
			out[idx[cur]].Topic = strings.TrimSuffix(t[len(t)-1], "/#")
		}
	}
	for _, u := range pw.order {
		if _, ok := idx[u]; !ok {
			out = append(out, Account{User: u})
		}
	}
	// hanya akun yang punya password yang benar-benar bisa masuk
	res := out[:0]
	for _, a := range out {
		if _, ok := pw.hash[a.User]; ok {
			res = append(res, a)
		}
	}
	return res, pw, nil
}

// Save menambah atau mengubah akun. password kosong = hash lama dipertahankan (akun harus sudah ada).
func (f *Files) Save(user, topic, password string) error {
	if !userRe.MatchString(user) {
		return ErrBadUser
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	accs, pw, err := f.list()
	if err != nil {
		return err
	}
	i := index(accs, user)
	if i < 0 {
		if password == "" {
			return ErrNotFound
		}
		accs = append(accs, Account{User: user})
		pw.order = append(pw.order, user)
		i = len(accs) - 1
	}
	accs[i].Topic = topic
	if password != "" {
		if pw.hash[user], err = Hash(password); err != nil {
			return err
		}
	}
	return f.write(accs, pw)
}

func (f *Files) Delete(user string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	accs, pw, err := f.list()
	if err != nil {
		return err
	}
	i := index(accs, user)
	if i < 0 {
		return ErrNotFound
	}
	accs = append(accs[:i], accs[i+1:]...)
	delete(pw.hash, user)
	return f.write(accs, pw)
}

func index(accs []Account, user string) int {
	for i, a := range accs {
		if a.User == user {
			return i
		}
	}
	return -1
}

// write menimpa isi file di tempat (izin dan pemilik file tetap). ACL ditulis dulu, lalu password.
func (f *Files) write(accs []Account, pw *passwd) error {
	var acl strings.Builder
	acl.WriteString("# Dikelola dari web AWLR (Pengaturan > Akun & Topik MQTT).\n")
	for _, a := range accs {
		if a.Topic == "" {
			fmt.Fprintf(&acl, "\n# tanpa topik: tidak boleh kirim apa pun\nuser %s\n", a.User)
			continue
		}
		fmt.Fprintf(&acl, "\nuser %s\ntopic readwrite %s/#\n", a.User, a.Topic)
	}
	var p strings.Builder
	for _, u := range pw.order {
		if h, ok := pw.hash[u]; ok {
			p.WriteString(u + ":" + h + "\n")
		}
	}
	if err := os.WriteFile(f.ACL, []byte(acl.String()), 0); err != nil {
		return fmt.Errorf("tulis ACL: %w", err)
	}
	if err := os.WriteFile(f.Passwd, []byte(p.String()), 0); err != nil {
		return fmt.Errorf("tulis password: %w", err)
	}
	return nil
}

type passwd struct {
	order []string
	hash  map[string]string
}

func readPasswd(path string) (*passwd, error) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	p := &passwd{hash: map[string]string{}}
	sc := bufio.NewScanner(fh)
	for sc.Scan() {
		u, h, ok := strings.Cut(strings.TrimSpace(sc.Text()), ":")
		if !ok || u == "" || strings.HasPrefix(u, "#") {
			continue
		}
		if _, dup := p.hash[u]; !dup {
			p.order = append(p.order, u)
		}
		p.hash[u] = h
	}
	return p, sc.Err()
}

// Hash membuat hash format mosquitto 2.x ($7$ = PBKDF2-SHA512, 101 iterasi, salt 12 byte).
func Hash(password string) (string, error) {
	salt := make([]byte, 12)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	return hashWith(password, salt)
}

func hashWith(password string, salt []byte) (string, error) {
	d, err := pbkdf2.Key(sha512.New, password, salt, 101, 64)
	if err != nil {
		return "", err
	}
	return "$7$101$" + base64.StdEncoding.EncodeToString(salt) + "$" + base64.StdEncoding.EncodeToString(d), nil
}

// RandomPassword: 26 karakter acak (128 bit).
func RandomPassword() string { return rand.Text() }
