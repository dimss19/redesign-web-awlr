package backup

import "errors"

// shortcut: cek sisa disk dilewati di Windows (hanya untuk pengembangan), tambahkan bila produksi di Windows.
func freeBytes(string) (int64, error) { return 0, errors.New("tidak didukung") }
