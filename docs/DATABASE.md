# SIKAT — Rancangan Database

> Status: **sesuai implementasi (PHASE 9).** Sumber kebenaran skema adalah migrasi
> goose di folder [`migrations/`](../migrations) (00001–00012, 00015–00029); dokumen ini
> menjelaskan maksud & aturannya. `schema-draft.sql` adalah rancangan PHASE 0
> (referensi sejarah; perbedaan dicatat di §0). Diagram relasi: [`ERD.md`](ERD.md).

## 0. Migrasi & perbedaan dari rancangan PHASE 0

| Migrasi | Isi |
|---|---|
| 00001_init | Organisasi, katalog, perangkat, sistem, audit |
| 00002_seed_config | Konfigurasi awal (bidang, jenis gangguan, alasan tunda, pengaturan) |
| 00003_qr_tickets | QR, tiket, penugasan, histori, komentar, lampiran, penomoran |
| 00004_seed_phase2 | Aturan prioritas awal, pengaturan upload |
| 00005_activities | Kegiatan internal & anggota |
| 00006_maintenance | Riwayat pemeliharaan, sparepart per entri, peringatan kerusakan berulang |
| 00007_sla | Kalender kerja, hari libur, kebijakan SLA, eskalasi, kolom siklus/revisi SLA tiket |
| 00008_notifications | Outbox, inbox, langganan & pengiriman push, preferensi per role |
| 00009_bidang_coordinator | `it_categories.coordinator_user_id` (satu koordinator per bidang) |
| 00010_triage | `it_categories.is_triage` (bidang Triase, unik), `tickets.reported_ticket_category_id` (jenis pilihan pelapor sebelum dikoreksi) |
| 00011_integration | `employees`, `integration_configs`, `integration_sync_logs`, `external_id_mappings`, `integration_imports` |
| 00012_backups | `backup_logs`, `attachments.file_deleted_at` (retensi foto), pengaturan `attachments.retention_days` |
| 00013–00014 | Dipakai tim server di produksi (kompatibilitas data lama); belum ada di repositori ini |
| 00015_uniform_codes | Kode lama diseragamkan ke format otomatis (UNT/RNG/BDG/KAT/ALS/SPR/PRK); `legacy_codes` (kode sebelum diseragamkan); `pending_reasons.requires_note` |
| 00017_lapor_per_bidang | QR jenis `GLOBAL` (satu yang aktif, `active_global`); `it_categories.reporter_help` (penjelasan bidang untuk pelapor); jenis gangguan Mutu, hak akses, dan "Lainnya (bidang)"; `lapor_per_bidang_lama` (untuk Down) |
| 00018_pegawai_dari_simrs | Tabel `employees` dihapus (nama pegawai diambil dari API pegawai SIMRS); jejak integrasi pegawai dihapus dan `EMPLOYEE` dibuang dari `entity_type` tabel integrasi. Down membuat ulang tabel kosong |
| 00029_alasan_tunda_bawaan | Data saja: bila tidak ada `pending_reasons` aktif, alasan bawaan diaktifkan kembali/ditambah (kode ALS-NN berikutnya, `number_sequences` ikut naik). Down tidak mengubah data |
| 00028_kajian_link | `proposals.link` VARCHAR(500) NULL: tautan pendukung kajian (http/https, opsional). Down menghapus kolom |
| 00027_lampiran_pdf | CHECK `chk_attachments_mime` menerima `application/pdf` selain foto. Down gagal bila sudah ada lampiran PDF (data tidak dihapus otomatis) |
| 00026_realisasi_kajian | `proposals.realization` (PLANNED/PARTIAL/DELIVERED/DONE, dihitung aplikasi dari rincian barang), tabel `proposal_items` (barang yang diminta: jumlah diminta, datang, diserahkan; CHECK datang ≤ diminta, diserahkan ≤ datang) dan `proposal_item_logs` (catatan barang datang/diserahkan: jumlah, tanggal, keterangan, pencatat). Down menghapus kedua tabel dan kolom status |
| 00025_kepala_instalasi | Role `HEAD` (Kepala Instalasi IT) beserta preferensi notifikasinya; preferensi `PROPOSAL_SUBMITTED` dihapus. `proposals`: tambah `ticket_id` (tiket asal) dan `created_by` (penginput; kajian lama = admin penerima), `requester_name` opsional; hapus token, kontak, QR, dan status/penerimaan. Down mengembalikan kolom lama (kajian dianggap diterima, token NULL) dan memindahkan pengguna Kepala ke Admin IT |
| 00024_form_per_jenis | `ticket_categories.ask_impact`, `ask_replacement`, `ask_since`, `ask_asset`, `ask_photo` (pertanyaan form lapor per jenis; bawaan TRUE) beserta pemetaan jenis bawaan. Down menghapus kolomnya |
| 00023_amprah_zoom | Jenis gangguan "Amprah link Zoom meeting" (Pelayanan & Support, prioritas Rendah). Down menghapusnya bila belum dipakai, atau menonaktifkannya bila sudah dirujuk |
| 00022_ruangan_simrs | Tabel `simrs_department_units` (pemetaan manual nomor departemen SIMRS → unit SIKAT; beberapa departemen boleh ke unit yang sama) dan konfigurasi ruangan: provider `SIMRS_API`, tiap 60 menit, `PREFER_SOURCE`. Down menghapus pemetaan dan mengembalikan ruangan ke sumber lokal (ruangan yang sudah diambil tetap ada) |
| 00021_kajian | Tabel `proposals` (arsip kajian kebutuhan perangkat/sistem baru beserta metadata dokumennya; status `SUBMITTED` → `RECEIVED`) preferensi notifikasi `PROPOSAL_SUBMITTED` (Admin: push), dan `ticket_categories.proposal_kind` (jenis gangguan jalur kajian: "Permintaan perangkat baru" = DEVICE, "Usulan sistem atau fitur baru" = SYSTEM). Down menghapus tabel, kolom, preferensi, dan notifikasinya; file dokumen di disk tidak dihapus |
| 00020_lisensi | Tabel `licenses` (daftar lisensi, `expires_at` NULL = tanpa batas, `CHECK started_at <= expires_at`) dan preferensi notifikasi `LICENSE_EXPIRY` (Admin: push). Down menghapus tabel, preferensi, dan notifikasi lisensi |
| 00019_stok_sparepart | `spare_parts.default_unit_cost` dihapus; `spare_parts.stock` DECIMAL(10,2) ditambahkan (awal 0, `CHECK stock >= 0`). Down mengembalikan kolom harga (kosong) dan menghapus stok |
| 00016_bidang_fungsi | Bidang mengikuti 6 koordinator (Pelayanan & Support, Administrasi & Inventaris, Mutu, ERM, System Developer, Keamanan Sistem); bidang teknis lama dilebur dan dinonaktifkan, rujukannya dipindah; jenis gangguan & jenis kegiatan baru; `bidang_lama`, `bidang_lama_relasi` (untuk Down) |

Perbedaan penting dari rancangan: `push_deliveries` ditambahkan (antrean push per
perangkat dengan retry); `integration_configs` belum menyimpan rahasia terenkripsi
(belum ada adapter SIMRS); `employees` sempat ditambahkan sebagai direktori pegawai
lalu dihapus di 00018 (diganti API pegawai SIMRS); penomoran memakai tabel `number_sequences`.

---

## 1. Konvensi

| Aturan | Nilai |
|---|---|
| Engine / charset | InnoDB, `utf8mb4`, `utf8mb4_0900_ai_ci` |
| Primary key | `id BIGINT UNSIGNED AUTO_INCREMENT` (kecuali tabel relasi/kunci alami) |
| Timestamp | `DATETIME(3)` **UTC**; koneksi dipaksa `time_zone='+00:00'`; tampil sebagai Asia/Makassar |
| Tanggal bisnis | `DATE` dalam WITA (mis. `internal_activities.activity_date`, `sla_holidays.holiday_date`) |
| Uang | `DECIMAL(14,2)` (Rupiah) |
| Enum status | `ENUM` MySQL untuk nilai tetap yang dipakai logika kode; label Indonesia ada di kode |
| Master data | Tidak dihapus bila sudah dipakai; dinonaktifkan via `is_active`. FK default **RESTRICT**. |
| Perangkat | Tidak dihapus; status `DISPOSED` ("Dihapus dari inventaris") |
| Tiket | Tidak dihapus (trigger); batal = status `CANCELLED` + alasan |
| Histori | `ticket_histories`, `audit_logs`, `ticket_comments`: tanpa UPDATE/DELETE (trigger). `asset_maintenance_histories`: tanpa DELETE; koreksi biaya/catatan tercatat di `audit_logs`. |
| Data sinkronisasi | Kolom `source`, `local_modified_at`, `last_synced_at` pada departments, rooms, users, assets |
| Versi minimal | MySQL **8.0.16+** (CHECK constraint ditegakkan) |

Kata tercadang yang perlu dihindari (ditemukan saat validasi): `last_value`
(fungsi window MySQL 8) → dipakai `current_value`.

---

## 2. Katalog Tabel

Tabel dari master prompt (✓) dan tambahan yang diperlukan (＋) beserta alasannya.

### 2.1 Organisasi & pengguna

| Tabel | | Isi | Catatan |
|---|:-:|---|---|
| `roles` | ✓ | HEAD, ADMIN, COORDINATOR, TECHNICIAN | Permission di kode (matriks); baris lain tidak punya hak akses |
| `users` | ✓ | Akun petugas IT | Argon2id, lockout (`failed_login_count`, `locked_until`), wajib ganti password pertama kali |
| `user_competencies` | ＋ | Petugas ↔ bidang | Filter antrean "sesuai kemampuan saya" (master prompt §10) |
| `departments` | ✓ | Unit/bagian | `is_critical_service` → input otomatis mesin prioritas |
| `rooms` | ✓ | Ruangan milik unit | `is_critical_service` NULL = ikut unit |

### 2.2 Katalog

| Tabel | | Isi |
|---|:-:|---|
| `it_categories` | ✓ | **Bidang** (Hardware, Software & SIMRS, Jaringan, Server, …). `coordinator_user_id`: satu koordinator per bidang; `is_triage`: bidang Triase (unik) untuk masalah di luar daftar. |
| `ticket_categories` | ✓ | **Jenis gangguan** bahasa awam ("Komputer tidak menyala", "Tidak bisa cetak"), terhubung ke bidang + `default_priority` |
| `action_templates` | ✓ | Teks tindakan siap pakai untuk petugas |
| `pending_reasons` | ＋ | Alasan tunda siap pakai + flag `pauses_sla` (penghentian SLA hanya bila dikonfigurasi) |
| `activity_types` | ＋ | Jenis kegiatan internal (Maintenance, Instalasi, Rapat, …) — bukan hardcode |

### 2.3 Perangkat, QR & pemeliharaan

| Tabel | | Isi | Integritas penting |
|---|:-:|---|---|
| `asset_categories` | ✓ | Komputer, Printer, Switch, … | – |
| `assets` | ✓ | Master perangkat | `asset_code` unik; field selain kode/nama/kategori opsional |
| `qr_codes` | ✓ | Token QR ruangan/perangkat | CHECK target sesuai tipe; UNIQUE generated → **satu QR aktif per ruangan/perangkat**; regenerate = nonaktifkan lama + buat baru (`generation`, `replaced_by_id`) |
| `asset_maintenance_histories` | ✓ | Timeline perbaikan/pemeliharaan perangkat | `repair_minutes` & `downtime_minutes` = generated column; UNIQUE (tiket, perangkat, siklus) mencegah entri ganda; CHECK sumber |
| `spare_parts` | ✓ | Katalog sparepart + stok | `stock` ≥ 0 |
| `proposals` | ＋ | Arsip kajian kebutuhan perangkat/sistem baru, diinput Kepala Instalasi IT | `ticket_id` = tiket permintaan asal (opsional); `created_by` = penginput; dokumen PDF/Word/Excel di `storage/kajian` (`file_key`, `file_sha256`); `realization` = status realisasi (Belum terealisasi → Terealisasi sebagian → Menunggu distribusi → Selesai), dihitung ulang setiap rincian/catatan berubah; `link` = tautan pendukung opsional (sejak `00028`) |
| `proposal_items` | ＋ | Barang yang diminta dalam kajian | `qty` diminta, `received_qty` datang, `distributed_qty` diserahkan ke user (penjumlahan `proposal_item_logs`, dikunci `FOR UPDATE`); hanya bisa dihapus bila belum ada catatan |
| `proposal_item_logs` | ＋ | Catatan barang datang (`RECEIVED`) atau diserahkan ke user (`DISTRIBUTED`) | `happened_on` tidak boleh di masa depan; `note` wajib untuk penyerahan (unit/penerima); dibatalkan = dihapus (tercatat di jejak audit) |
| `licenses` | ＋ | Lisensi perangkat lunak/layanan dan tanggal berakhirnya | `code` unik; `started_at` ≤ `expires_at`; index (`is_active`, `expires_at`) untuk pemeriksaan pengingat |
| `maintenance_parts` | ✓ | Sparepart per entri pemeliharaan | `unit_cost`/`line_cost` arsip harga sebelum 00019 (tidak dipakai aplikasi) |
| `asset_alerts` | ＋ | Peringatan kerusakan berulang + keputusan koordinator | UNIQUE generated → maks satu alert terbuka per perangkat; CHECK alert ditutup wajib punya keputusan |

### 2.4 Tiket

| Tabel | | Isi | Integritas penting |
|---|:-:|---|---|
| `number_sequences` | ＋ | Penomoran TKT/KEG per tahun | Alokasi atomik `LAST_INSERT_ID(expr)` |
| `tickets` | ✓ | Tiket | CHECK: PENDING wajib alasan; RESOLVED/CLOSED wajib tindakan + hasil + `resolved_at`; status selain NEW/CANCELLED wajib `assignee_id`. Nilai SLA disalin saat dibuat. Token pelapor disimpan sebagai SHA-256. |
| `ticket_assignments` | ✓ | Riwayat penugasan (utama & pendukung) | UNIQUE generated → **maks satu PJ utama aktif per tiket**; user tidak dobel aktif |
| `ticket_histories` | ✓ | Semua kejadian tiket | Append-only (trigger); CHECK actor USER wajib `actor_user_id` |
| `ticket_comments` | ✓ | Komentar pelapor/petugas, catatan internal | Append-only |
| `attachments` | ✓ | Foto/PDF tiket, kegiatan, pemeliharaan | CHECK tepat satu pemilik; CHECK MIME jpeg/png/webp/pdf (sejak `00027`); `width`/`height` NULL untuk PDF; `file_deleted_at` = file dihapus sesuai retensi (metadata tetap) |

### 2.5 Prioritas & SLA

| Tabel | | Isi | Integritas penting |
|---|:-:|---|---|
| `priority_rules` | ✓ | Aturan berurutan, kondisi opsional | CHECK rentang min ≤ max; `replacement_in` bertipe SET |
| `sla_policies` | ✓ | Target respons & penyelesaian | UNIQUE generated `match_key` → tidak ada dua kebijakan aktif untuk kombinasi sama; CHECK resolusi ≥ respons |
| `sla_calendars` | ✓ | Kalender kerja (24/7 atau jam kerja) | Maks satu kalender default |
| `sla_calendar_hours` | ＋ | Jam kerja per hari | CHECK hari 1–7, mulai < selesai (shift lewat tengah malam dipecah 2 baris) |
| `sla_holidays` | ＋ | Hari libur per kalender | UNIQUE (kalender, tanggal) |
| `sla_escalations` | ✓ | Kejadian peringatan/pelanggaran SLA | UNIQUE (tiket, jenis, siklus, level) → `INSERT IGNORE` idempoten |

### 2.6 Kegiatan internal

| Tabel | | Isi | Integritas penting |
|---|:-:|---|---|
| `internal_activities` | ✓ | Kegiatan non-tiket | `duration_minutes` generated; CHECK selesai ≥ mulai; status DONE wajib hasil. Boleh dihapus pembuatnya atau Kepala Instalasi (anggota & lampiran ikut dihapus, diaudit) kecuali sudah dirujuk `asset_maintenance_histories` (append-only) |
| `activity_members` | ✓ | Pelaksana & pendukung | UNIQUE generated → satu pelaksana utama |

### 2.7 Notifikasi

| Tabel | | Isi | Integritas penting |
|---|:-:|---|---|
| `outbox_events` | ＋ | Event domain yang ditulis dalam transaksi bisnis | UNIQUE `dedupe_key`; retry via `attempts`/`next_attempt_at` |
| `notifications` | ✓ | Inbox in-app per user + status push | UNIQUE (user, event) |
| `push_subscriptions` | ✓ | Endpoint Web Push per perangkat | UNIQUE hash endpoint; hanya host push service resmi; nonaktif otomatis saat 404/410 |
| `push_deliveries` | ＋ | Pengiriman push per notifikasi × perangkat | UNIQUE (notifikasi, perangkat); retry, kedaluwarsa 1 jam |
| `notification_preferences` | ＋ | Event × role → inbox/push + cakupan | UNIQUE (role, event) |

### 2.8 Integrasi & sistem

| Tabel | | Isi |
|---|:-:|---|
| `integration_configs` | ✓ | Provider per entitas, jadwal, kebijakan konflik, percobaan ulang |
| `integration_imports` | ＋ | File CSV yang menunggu pratinjau → terapkan (isi dibuang setelah diterapkan/7 hari) |
| `integration_sync_logs` | ✓ | Hasil tiap sinkronisasi (jumlah tambah/ubah/lewati/konflik/gagal, error) |
| `simrs_department_units` | ＋ | Pemetaan departemen SIMRS (`objectdepartemenfk`) → unit SIKAT untuk sinkron ruangan | PK nomor departemen SIMRS; FK unit |
| `external_id_mappings` | ✓ | `(source, entity, external_id) ↔ local_id`, hash payload terakhir |
| `audit_logs` | ✓ | Login, perubahan master/konfigurasi (before/after JSON) — append-only |
| `system_settings` | ✓ | Key-value bertipe (ambang kerusakan berulang, auto-close, batas upload, …) |
| `sessions` | ＋ | Session server-side (skema `scs` mysqlstore) |
| `backup_logs` | ＋ | Riwayat backup (file, ukuran, SHA-256, versi migrasi, jumlah baris tabel utama) & hasil uji restore |

---

## 3. Keputusan Desain Penting

### 3.1 Snapshot vs referensi

Tiket menyimpan **referensi** (`room_id`, `asset_id`, `ticket_category_id`) dan
**snapshot** nilai yang tidak boleh berubah mengikuti master:

- `it_category_id` (bidang saat itu), `critical_service` (status kritis unit saat itu)
- Nilai SLA (`sla_response_minutes`, `sla_resolution_minutes`, `sla_warn_pct`, `sla_allow_pause`, `sla_calendar_id`)
- `priority_rule_id` (aturan yang menghasilkan prioritas)

Dengan begitu laporan bulan lalu tidak berubah ketika admin mengubah kategori
atau kebijakan SLA hari ini.

### 3.2 Perangkat pindah ruangan

QR perangkat **tidak** menyimpan ruangan; ruangan diambil dari `assets.room_id`
saat dipindai. Tiket menyimpan `room_id` saat pengajuan, sehingga riwayat tetap
menunjukkan lokasi saat kejadian. Perpindahan dicatat sebagai
`asset_maintenance_histories.maintenance_type = 'RELOCATION'` + audit log.

### 3.3 Riwayat perangkat dibentuk otomatis

| Kejadian | Entri `asset_maintenance_histories` |
|---|---|
| Tiket ber-`asset_id` → RESOLVED | `CORRECTIVE`, `source=TICKET`, isi dari form penyelesaian; `ticket_cycle` = `tickets.sla_cycle` |
| Tiket dibuka ulang lalu RESOLVED lagi | Entri baru dengan siklus berikutnya (tidak menimpa) |
| Kegiatan internal ber-`asset_id` selesai | sesuai jenis kegiatan (`PREVENTIVE`/`INSPECTION`/`INSTALLATION`), `source=ACTIVITY` |
| Koordinator menutup `asset_alerts` | `ALERT_DECISION`, `source=ALERT` |
| Input manual koordinator (perbaikan di luar sistem) | `source=MANUAL` |

Statistik halaman perangkat:

| Statistik | Rumus |
|---|---|
| Jumlah kerusakan | `COUNT(tickets)` untuk perangkat (tidak termasuk CANCELLED) |
| Jumlah perbaikan | `COUNT(asset_maintenance_histories)` tipe CORRECTIVE |
| Gangguan berulang | tiket dalam jendela `repeat_damage.window_days` |
| Total downtime | `SUM(downtime_minutes)` |
| Total biaya | `SUM(service_cost)` (biaya jasa/vendor; sparepart tidak berharga sejak 00019) |
| Perawatan terakhir | `MAX(finished_at)` |

### 3.4 Stok sparepart

Sejak 00019 `spare_parts` menyimpan stok tanpa harga. Admin mengisi dan
menyesuaikan stok di Master Data › Sparepart (nilai mutlak, tercatat di jejak
audit perubahan master). Saat sparepart dicatat pada entri pemeliharaan, baris
sparepart dikunci (`SELECT ... FOR UPDATE`), pemakaian per sparepart dijumlahkan
dan ditolak bila melebihi stok, lalu `stock` dikurangi dalam transaksi yang sama.
Membatalkan entri (void) mengembalikan stok sebanyak `maintenance_parts.quantity`
entri itu. Tidak ada tabel mutasi stok masuk/keluar terpisah.

Sparepart dicatat pada entri pemeliharaan perangkat. Tiket tanpa
perangkat terdaftar tidak mencatat sparepart (form penyelesaian akan mendorong
petugas menautkan perangkat).

### 3.5 Kolom `downtime_minutes`

Dihitung dari `problem_started_at` (perkiraan awal gangguan dari pelapor, atau
`tickets.created_at` bila kosong) sampai `finished_at` (= `service_restored_at`
atau `resolved_at`). Jika data awal tidak tersedia, kolom NULL — tidak dikarang.

---

## 4. Pola Query Kritis

### Antrean petugas

```sql
SELECT ... FROM tickets t
 WHERE t.status = 'NEW'
   AND (:only_mine_competency = 0 OR t.it_category_id IN (SELECT it_category_id FROM user_competencies WHERE user_id = :uid))
 ORDER BY FIELD(t.priority,'CRITICAL','HIGH','MEDIUM','LOW'), t.response_due_at, t.created_at
 LIMIT 50;
-- index: ix_tickets_queue (status, priority, created_at)
```

### Worker SLA (setiap menit)

```sql
SELECT id FROM tickets
 WHERE status IN ('NEW') AND response_due_at <= :now_plus_warning_window;      -- ix_tickets_resp_due
SELECT id FROM tickets
 WHERE status IN ('CLAIMED','IN_PROGRESS','PENDING') AND resolution_due_at <= :now_plus_warning_window; -- ix_tickets_reso_due
```

Persentase pemakaian dihitung di Go dengan kalender (bukan di SQL), lalu
`INSERT IGNORE INTO sla_escalations`.

### Kerusakan berulang

```sql
SELECT COUNT(*) FROM tickets
 WHERE asset_id = ? AND status <> 'CANCELLED' AND created_at >= ?;   -- ix_tickets_asset
```

### Beban kerja petugas

```sql
SELECT a.user_id, a.role, COUNT(*) FROM ticket_assignments a
  JOIN tickets t ON t.id = a.ticket_id
 WHERE a.released_at IS NULL AND t.status IN ('CLAIMED','IN_PROGRESS','PENDING')
 GROUP BY a.user_id, a.role;                                          -- ix_tassign_user
```

### Laporan koordinator (pengganti spreadsheet)

`UNION ALL` dua sumber dengan kolom identitas jenis pekerjaan:

```sql
SELECT 'TIKET' AS jenis, t.ticket_no AS nomor, DATE(CONVERT_TZ(t.resolved_at,'+00:00','+08:00')) AS tanggal, ...
  FROM tickets t WHERE t.resolved_at BETWEEN :from_utc AND :to_utc AND t.status IN ('RESOLVED','CLOSED')
UNION ALL
SELECT 'KEGIATAN', a.activity_no, a.activity_date, ...
  FROM internal_activities a WHERE a.activity_date BETWEEN :from_date AND :to_date AND a.status = 'DONE'
ORDER BY tanggal, nomor;
```

> `CONVERT_TZ` dengan offset numerik tidak butuh tabel zona waktu MySQL. WITA
> tidak memakai DST, sehingga `+08:00` aman. Rentang `:from_utc/:to_utc` tetap
> dihitung di Go dari tanggal WITA.

---

## 5. Konfigurasi Awal (seed, bukan data produksi palsu)

Hanya data **konfigurasi** yang dibutuhkan agar sistem dapat berjalan; semuanya
dapat diubah admin. Master data rumah sakit (unit, ruangan, perangkat)
**tidak** di-seed.

| Data | Isi awal |
|---|---|
| `roles` | ADMIN, COORDINATOR, TECHNICIAN; HEAD dari migrasi `00025` |
| Akun admin | Dibuat lewat `sikat create-admin` (interaktif), tidak ada password default di kode |
| `it_categories`, `ticket_categories`, `activity_types`, `pending_reasons` | Usulan daftar umum (dapat diedit sebelum go-live) — lihat pertanyaan terbuka |
| `sla_calendars` | "24 jam" (default) dan "Jam kerja" (Senin–Jumat 08:00–16:00, Sabtu 08:00–12:00) |
| `sla_policies` | Satu kebijakan per prioritas (angka awal — **perlu persetujuan**) |
| `priority_rules` | 5 aturan contoh di `ARCHITECTURE.md §6.2` |
| `notification_preferences` | Matriks default per role |
| `system_settings` | `repeat_damage.threshold=3`, `repeat_damage.window_days=90`, `ticket.auto_close_days=3`, `upload.max_mb=5`, `upload.max_files=3`, `backup.retention_days=14`, nama RS |

---

## 6. Retensi & Ukuran

Perkiraan beban RS tipe menengah: ratusan s.d. ~2.000 tiket/bulan → < 25 ribu
tiket/tahun; histori ~10 baris/tiket. Ini kecil untuk MySQL; index di atas
sudah cukup. Yang tumbuh paling cepat adalah **file foto** — dikompres di klien
(maks ~1600 px) dan di server. Kebijakan retensi foto (mis. hapus foto tiket
CLOSED > 2 tahun, metadata tetap) diputuskan bersama pihak RS.

**Implementasi (PHASE 9):** pengaturan `attachments.retention_days` (default 730,
0 = selamanya). Worker `retensi-lampiran` menghapus file foto tiket yang sudah
ditutup/dibatalkan lewat masa simpan dan mengisi `file_deleted_at`; foto
kegiatan & pemeliharaan tidak tersentuh. Uji beban PHASE 9: 20.000 tiket dan
54.000 histori — halaman utama p95 < 1 detik dengan 20 pengguna bersamaan.
