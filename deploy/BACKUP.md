# Backup & pemulihan database

Backup dibuat aplikasi (menu **Pengaturan > Backup Database**) dengan `pg_dump --format=custom`:
otomatis setiap hari pukul 01.00, disimpan 7 terakhir dan maksimal 1 GB total, dibatalkan bila sisa
disk < 2 GB. Folder: `AWLR_BACKUP_DIR` di `.env` (bawaan `backup/` di folder kerja).

## Memulihkan (menimpa semua data yang ada)

Contoh untuk database TimescaleDB di container `awlr-db` (lihat `docker-compose` server).

Pakai `pg_restore` di **host** (bukan di dalam container): berkas dibuat oleh pg_dump versi host
(18), sedangkan pg_restore di container (16) tidak bisa membacanya.

```bash
sudo systemctl stop awlr
F=/opt/awlr/backup/awlr-YYYYMMDD-HHMMSS.dump
export PGPASSWORD=...   # DB_PASSWORD dari /opt/awlr/stack/secrets.env
docker exec -i awlr-db psql -U awlr -d postgres -c "DROP DATABASE awlr" -c "CREATE DATABASE awlr"
docker exec -i awlr-db psql -U awlr -d awlr -c "CREATE EXTENSION IF NOT EXISTS timescaledb" -c "SELECT timescaledb_pre_restore()"
pg_restore -h 127.0.0.1 -p 5433 -U awlr -d awlr --no-owner "$F"
docker exec -i awlr-db psql -U awlr -d awlr -c "SELECT timescaledb_post_restore()"
sudo systemctl start awlr
```

Satu galat `unrecognized configuration parameter "transaction_timeout"` wajar (pengaturan PostgreSQL
17+ yang tidak dikenal server 16) dan boleh diabaikan. Langkah ini sudah diuji ke database percobaan.

Sebelum memulihkan, buat dulu backup data yang sekarang.
