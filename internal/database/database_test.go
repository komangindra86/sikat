package database_test

import (
	"context"
	"io/fs"
	"strconv"
	"strings"
	"testing"
	"time"

	"sikat"
	"sikat/internal/database"
	"sikat/internal/testutil"
)

func TestPrepareDSN(t *testing.T) {
	dsn, err := database.PrepareDSN("u:p@tcp(127.0.0.1:3306)/sikat")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"parseTime=true", "time_zone=%27%2B00%3A00%27", "sql_mode="} {
		if !strings.Contains(dsn, want) {
			t.Errorf("DSN harus memuat %s: %s", want, dsn)
		}
	}
	if _, err := database.PrepareDSN("::bukan dsn::"); err == nil {
		t.Fatal("DSN rusak harus error")
	}
}

func TestMigrationsDownAndUp(t *testing.T) {
	db := testutil.DB(t) // sudah Up
	mfs, _ := fs.Sub(sikat.MigrationsFS, "migrations")
	m, err := database.NewMigrator(db, mfs)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := m.Reset(ctx); err != nil {
		t.Fatalf("down semua migrasi gagal: %v", err)
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'users'`); n != 0 {
		t.Fatal("tabel users harus terhapus setelah reset")
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatalf("up ulang gagal: %v", err)
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM roles`); n != 4 {
		t.Fatalf("seed role harus 4 (termasuk Kepala Instalasi), dapat %d", n)
	}
}

func TestSessionTimeZoneIsUTC(t *testing.T) {
	db := testutil.DB(t)
	var tz string
	if err := db.QueryRow(`SELECT @@session.time_zone`).Scan(&tz); err != nil {
		t.Fatal(err)
	}
	if tz != "+00:00" {
		t.Fatalf("time_zone sesi harus +00:00, dapat %s", tz)
	}
	var now time.Time
	if err := db.QueryRow(`SELECT UTC_TIMESTAMP(3)`).Scan(&now); err != nil {
		t.Fatal(err)
	}
	if now.Location() != time.UTC {
		t.Fatalf("waktu harus diparse sebagai UTC, dapat %v", now.Location())
	}
}

func TestAuditLogIsAppendOnly(t *testing.T) {
	db := testutil.DB(t)
	if _, err := db.Exec(`INSERT INTO audit_logs (actor_type, action, created_at) VALUES ('SYSTEM','test', UTC_TIMESTAMP(3))`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE audit_logs SET action = 'ubah'`); err == nil {
		t.Fatal("UPDATE audit_logs harus ditolak trigger")
	}
	if _, err := db.Exec(`DELETE FROM audit_logs`); err == nil {
		t.Fatal("DELETE audit_logs harus ditolak trigger")
	}
}

func TestErrorHelpers(t *testing.T) {
	db := testutil.DB(t)
	now := time.Now().UTC()
	_, err := db.Exec(`INSERT INTO departments (code, name, created_at, updated_at) VALUES ('A','A',?,?), ('A','B',?,?)`, now, now, now, now)
	if key, ok := database.DuplicateKey(err); !ok || key != "uq_departments_code" {
		t.Fatalf("DuplicateKey = %q,%v (%v)", key, ok, err)
	}
	_, err = db.Exec(`INSERT INTO rooms (department_id, code, name, created_at, updated_at) VALUES (9999,'R','R',?,?)`, now, now)
	if !database.IsForeignKeyMissing(err) {
		t.Fatalf("harus terdeteksi FK tidak ada: %v", err)
	}
	_, err = db.Exec(`INSERT INTO spare_parts (code, name, stock, created_at, updated_at) VALUES ('X','X',-1,?,?)`, now, now)
	if name, ok := database.CheckConstraint(err); !ok || name != "chk_spare_parts_stock" {
		t.Fatalf("CheckConstraint = %q,%v (%v)", name, ok, err)
	}
}

func TestUniformCodesMigration(t *testing.T) {
	db := testutil.DB(t) // sudah Up, termasuk 00015 dan 00016
	ctx := context.Background()
	code := func(q string, args ...any) string {
		t.Helper()
		var s string
		if err := db.QueryRow(q, args...).Scan(&s); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return s
	}

	// Instalasi baru: kode seed ikut seragam, urut sesuai urutan tampil.
	// Hardware diganti nama menjadi Pelayanan & Support oleh 00016; kodenya tetap.
	if c := code(`SELECT code FROM it_categories WHERE name = 'Pelayanan & Support'`); c != "BDG-01" {
		t.Fatalf("Pelayanan & Support (dulu Hardware) = %q, harus BDG-01", c)
	}
	if c := code(`SELECT code FROM it_categories WHERE is_triage`); c != "BDG-07" {
		t.Fatalf("Triase = %q, harus BDG-07", c)
	}
	if c := code(`SELECT code FROM pending_reasons WHERE label = 'Lainnya'`); c != "ALS-05" {
		t.Fatalf("alasan Lainnya = %q, harus ALS-05", c)
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM pending_reasons WHERE requires_note`); n != 1 ||
		code(`SELECT label FROM pending_reasons WHERE requires_note`) != "Lainnya" {
		t.Fatal(`hanya alasan "Lainnya" (dulu kode OTHER) yang wajib keterangan`)
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM it_categories WHERE NOT REGEXP_LIKE(code, '^BDG-[0-9]{2}$')`); n != 0 {
		t.Fatalf("%d bidang belum berformat BDG-NN", n)
	}

	// Down 00027 s.d. 00016, lalu 00015 → nama dan kode lama kembali.
	mfs, _ := fs.Sub(sikat.MigrationsFS, "migrations")
	m, err := database.NewMigrator(db, mfs)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"00029", "00028", "00027", "00026", "00025", "00024", "00023", "00022", "00021", "00020", "00019", "00018", "00017", "00016", "00015"} {
		if _, err := m.Down(ctx); err != nil {
			t.Fatalf("down %s: %v", v, err)
		}
	}
	if c := code(`SELECT code FROM it_categories WHERE name = 'Hardware'`); c != "HW" {
		t.Fatalf("setelah down Hardware = %q, harus HW", c)
	}

	// Data lama: kode bebas, kode yang sudah berformat baru, data SIMRS, nomor teralokasi.
	exec := func(q string, args ...any) int64 {
		t.Helper()
		res, err := db.Exec(q, args...)
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	now := time.Now().UTC()
	igd := exec(`INSERT INTO departments (code, name, created_at, updated_at) VALUES ('IGD','IGD',?,?)`, now, now)
	exec(`INSERT INTO departments (code, name, created_at, updated_at) VALUES ('UNT-002','Farmasi',?,?)`, now, now)
	exec(`INSERT INTO departments (code, name, source, created_at, updated_at) VALUES ('SIM-01','Radiologi','SIMRS',?,?)`, now, now)
	exec(`INSERT INTO number_sequences (name, year, current_value) VALUES ('UNT', 0, 5)`)
	// Pindahan dari aplikasi lama (tercatat CSV) berkode LEGACY-: ikut diseragamkan.
	legacyDept := exec(`INSERT INTO departments (code, name, source, created_at, updated_at) VALUES ('LEGACY-U3','Penunjang Medis','CSV',?,?)`, now, now)
	legacyRoom := exec(`INSERT INTO rooms (department_id, code, name, source, created_at, updated_at) VALUES (?, 'LEGACY-R16','BEDAH SENTRAL IBS','CSV',?,?)`, igd, now, now)
	exec(`INSERT INTO rooms (department_id, code, name, source, created_at, updated_at) VALUES (?, 'SIM-R1','Ruang SIMRS','SIMRS',?,?)`, igd, now, now)
	cat := exec(`INSERT INTO asset_categories (code, name, created_at, updated_at) VALUES ('PC','Komputer',?,?)`, now, now)
	// 31/12/2025 17.00 UTC = 01/01/2026 WITA
	a2026 := exec(`INSERT INTO assets (asset_code, name, asset_category_id, created_at, updated_at) VALUES ('IGD-PC-01','PC',?,'2025-12-31 17:00:00','2025-12-31 17:00:00')`, cat)
	a2025 := exec(`INSERT INTO assets (asset_code, name, asset_category_id, created_at, updated_at) VALUES ('KSR-01','PC',?,'2025-06-01 02:00:00','2025-06-01 02:00:00')`, cat)
	exec(`INSERT INTO assets (asset_code, name, asset_category_id, created_at, updated_at) VALUES ('PRK-2026-0001','PC',?,?,?)`, cat, now, now)

	if _, err := m.Up(ctx); err != nil {
		t.Fatalf("up 00015 dengan data lama: %v", err)
	}
	checks := []struct{ q, want string }{
		{`SELECT code FROM departments WHERE id = ` + itoa(igd), "UNT-006"},        // lanjut setelah nomor teralokasi (5)
		{`SELECT code FROM departments WHERE name = 'Farmasi'`, "UNT-002"},         // sudah berformat baru: tetap
		{`SELECT code FROM departments WHERE name = 'Radiologi'`, "SIM-01"},        // data SIMRS: tetap
		{`SELECT code FROM departments WHERE id = ` + itoa(legacyDept), "UNT-007"}, // LEGACY- dari CSV: ikut
		{`SELECT code FROM rooms WHERE id = ` + itoa(legacyRoom), "RNG-0001"},
		{`SELECT code FROM rooms WHERE name = 'Ruang SIMRS'`, "SIM-R1"},
		{`SELECT code FROM asset_categories WHERE id = ` + itoa(cat), "KAT-01"},
		{`SELECT asset_code FROM assets WHERE id = ` + itoa(a2026), "PRK-2026-0002"}, // tahun WITA
		{`SELECT asset_code FROM assets WHERE id = ` + itoa(a2025), "PRK-2025-0001"},
		{`SELECT old_code FROM legacy_codes WHERE table_name = 'departments' AND row_id = ` + itoa(igd), "IGD"},
		{`SELECT current_value FROM number_sequences WHERE name = 'PRK' AND year = 2026`, "2"},
	}
	for _, c := range checks {
		if got := code(c.q); got != c.want {
			t.Errorf("%s = %q, harus %q", c.q, got, c.want)
		}
	}
	// Relasi & pemetaan memakai ID: tidak berubah. Baris CSV yang kodenya diganti
	// ditandai lokal agar impor ulang tidak mengembalikan kode LEGACY- diam-diam.
	if testutil.Count(t, db, `SELECT COUNT(*) FROM departments WHERE id = ? AND local_modified_at IS NOT NULL`, legacyDept) != 1 {
		t.Error("baris CSV berkode LEGACY- harus ditandai local_modified_at")
	}
	if testutil.Count(t, db, `SELECT COUNT(*) FROM departments WHERE name = 'Radiologi' AND local_modified_at IS NULL`) != 1 {
		t.Error("baris SIMRS yang kodenya tidak diganti tidak boleh ditandai")
	}
	// Kode baru melanjutkan nomor setelah migrasi.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if c, err := database.NextCode(ctx, tx, "departments", "code", "UNT", 0, 3); err != nil || c != "UNT-008" {
		t.Fatalf("kode berikutnya = %q (%v), harus UNT-008", c, err)
	}
	// 00016 menambah 3 bidang (BDG-08 sampai BDG-10).
	if c, err := database.NextCode(ctx, tx, "it_categories", "code", "BDG", 0, 2); err != nil || c != "BDG-11" {
		t.Fatalf("kode bidang berikutnya = %q (%v), harus BDG-11", c, err)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestBidangFungsiMigration(t *testing.T) {
	db := testutil.DB(t) // sudah Up, termasuk 00016
	ctx := context.Background()
	str := func(q string, args ...any) string {
		t.Helper()
		var s string
		if err := db.QueryRow(q, args...).Scan(&s); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return s
	}
	bidangJenis := func(jenis string) string {
		return str(`SELECT c.name FROM ticket_categories t JOIN it_categories c ON c.id = t.it_category_id WHERE t.name = ?`, jenis)
	}

	// Bidang aktif: 6 fungsi koordinator + Triase, urut tampil.
	rows, err := db.Query(`SELECT name FROM it_categories WHERE is_active ORDER BY sort_order`)
	if err != nil {
		t.Fatal(err)
	}
	var aktif []string
	for rows.Next() {
		var n string
		_ = rows.Scan(&n)
		aktif = append(aktif, n)
	}
	rows.Close()
	want := "Pelayanan & Support,Administrasi & Inventaris,Mutu,ERM,System Developer,Keamanan Sistem,Triase / Belum terklasifikasi"
	if got := strings.Join(aktif, ","); got != want {
		t.Fatalf("bidang aktif = %s\nharus %s", got, want)
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM it_categories WHERE name IN ('Printer','Jaringan','Server & Infrastruktur') AND NOT is_active`); n != 3 {
		t.Fatalf("bidang yang dilebur harus nonaktif, dapat %d", n)
	}
	for jenis, bidang := range map[string]string{
		"Tidak bisa mencetak":                "Pelayanan & Support",
		"Internet atau jaringan mati":        "Pelayanan & Support",
		"Komputer tidak menyala":             "Pelayanan & Support",
		"SIMRS error atau tidak bisa dibuka": "ERM",
		"Lupa password atau akun terkunci":   "Keamanan Sistem",
		"Permintaan perangkat baru":          "Administrasi & Inventaris",
		"Usulan sistem atau fitur baru":      "System Developer",
		"Perbaikan sistem":                   "System Developer",
	} {
		if got := bidangJenis(jenis); got != bidang {
			t.Errorf("jenis gangguan %q di bidang %q, harus %q", jenis, got, bidang)
		}
	}
	if got := str(`SELECT c.name FROM activity_types a JOIN it_categories c ON c.id = a.it_category_id WHERE a.name = 'Inventarisasi'`); got != "Administrasi & Inventaris" {
		t.Errorf("kegiatan Inventarisasi di bidang %q", got)
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM activity_types a JOIN it_categories c ON c.id = a.it_category_id WHERE c.name = 'Mutu'`); n != 7 {
		t.Errorf("jenis kegiatan Mutu = %d, harus 7 (6 baru + Audit dan evaluasi)", n)
	}

	// Down → bidang teknis kembali; lalu kompetensi lama dipakai untuk menguji perpindahan.
	mfs, _ := fs.Sub(sikat.MigrationsFS, "migrations")
	m, err := database.NewMigrator(db, mfs)
	if err != nil {
		t.Fatal(err)
	}
	// down00016 membatalkan 00026 s.d. 00017 lebih dulu (migrasi terbaru) lalu 00016.
	down00016 := func() error {
		for _, want := range []string{"00029", "00028", "00027", "00026", "00025", "00024", "00023", "00022", "00021", "00020", "00019", "00018", "00017", "00016"} {
			got, err := m.Down(ctx)
			if err != nil {
				return err
			}
			if !strings.HasPrefix(got, want) {
				t.Fatalf("down %s, harus %s", got, want)
			}
		}
		return nil
	}
	if err := down00016(); err != nil {
		t.Fatalf("down 00016: %v", err)
	}
	if got := bidangJenis("Tidak bisa mencetak"); got != "Printer" {
		t.Fatalf("setelah down, Tidak bisa mencetak di %q, harus Printer", got)
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM it_categories WHERE name IN ('Mutu','Administrasi & Inventaris','System Developer')`); n != 0 {
		t.Fatalf("bidang baru harus terhapus setelah down, sisa %d", n)
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM ticket_categories WHERE name = 'Permintaan perangkat baru'`); n != 0 {
		t.Fatal("jenis gangguan baru harus terhapus setelah down")
	}
	uid := testutil.CreateUser(t, db, "tek.bidang", "TECHNICIAN", "password-uji-12345", false)
	if _, err := db.Exec(`INSERT INTO user_competencies (user_id, it_category_id, created_at)
		SELECT ?, id, UTC_TIMESTAMP(3) FROM it_categories WHERE name IN ('Printer','Jaringan','Software & SIMRS')`, uid); err != nil {
		t.Fatal(err)
	}

	if _, err := m.Up(ctx); err != nil {
		t.Fatalf("up 00016: %v", err)
	}
	komp := func() string {
		r, err := db.Query(`SELECT c.name FROM user_competencies u JOIN it_categories c ON c.id = u.it_category_id WHERE u.user_id = ? ORDER BY c.name`, uid)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		var out []string
		for r.Next() {
			var n string
			_ = r.Scan(&n)
			out = append(out, n)
		}
		return strings.Join(out, ",")
	}
	if got := komp(); got != "ERM,Pelayanan & Support" {
		t.Fatalf("kompetensi setelah up = %s, harus ERM,Pelayanan & Support", got)
	}
	if err := down00016(); err != nil {
		t.Fatalf("down 00016 kedua: %v", err)
	}
	if got := komp(); got != "Jaringan,Printer,Software & SIMRS" {
		t.Fatalf("kompetensi setelah down = %s, harus kembali Jaringan,Printer,Software & SIMRS", got)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatalf("up 00016 kedua: %v", err)
	}

	// Jenis gangguan baru yang sudah dirujuk (jenis pilihan pelapor di tiket, riwayat pemeliharaan)
	// tidak boleh menggagalkan Down: dibiarkan nonaktif, lalu Up berikutnya mengaktifkannya lagi.
	catID := func(name string) int64 {
		var id int64
		if err := db.QueryRow(`SELECT id FROM ticket_categories WHERE name = ?`, name).Scan(&id); err != nil {
			t.Fatalf("jenis %s: %v", name, err)
		}
		return id
	}
	now := time.Now().UTC()
	if _, err := db.Exec(`INSERT INTO tickets (ticket_no, public_token_hash, reporter_name, ticket_category_id, reported_ticket_category_id,
		it_category_id, description, impact_level, affected_scope, priority, created_at, updated_at)
		SELECT 'TKT-UJI-1', UNHEX(SHA2('uji', 256)), 'Pelapor', ?, ?, it_category_id, 'uji', 1, 1, 'LOW', ?, ? FROM ticket_categories WHERE id = ?`,
		catID("Komputer tidak menyala"), catID("Permintaan perangkat baru"), now, now, catID("Komputer tidak menyala")); err != nil {
		t.Fatal(err)
	}
	res, err := db.Exec(`INSERT INTO asset_categories (code, name, created_at, updated_at) VALUES ('KAT-UJI', 'Uji', ?, ?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	katID, _ := res.LastInsertId()
	res, err = db.Exec(`INSERT INTO assets (asset_code, name, asset_category_id, created_at, updated_at) VALUES ('PRK-UJI', 'PC', ?, ?, ?)`, katID, now, now)
	if err != nil {
		t.Fatal(err)
	}
	assetID, _ := res.LastInsertId()
	if _, err := db.Exec(`INSERT INTO asset_maintenance_histories (asset_id, maintenance_type, source, ticket_category_id, action_taken, result, finished_at, created_at, updated_at)
		VALUES (?, 'INSPECTION', 'MANUAL', ?, 'uji', 'DONE', ?, ?, ?)`, assetID, catID("Usulan sistem atau fitur baru"), now, now, now); err != nil {
		t.Fatal(err)
	}
	if err := down00016(); err != nil {
		t.Fatalf("down 00016 dengan jenis baru yang dirujuk: %v", err)
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM ticket_categories WHERE name IN ('Permintaan perangkat baru','Usulan sistem atau fitur baru') AND NOT is_active`); n != 2 {
		t.Fatalf("jenis yang dirujuk harus tetap ada dan nonaktif, dapat %d", n)
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM ticket_categories WHERE name = 'Perbaikan sistem'`); n != 0 {
		t.Fatal("jenis baru yang tidak dirujuk tetap dihapus")
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM it_categories WHERE name IN ('Administrasi & Inventaris','System Developer') AND NOT is_active`); n != 2 {
		t.Fatalf("bidang yang masih dirujuk harus tetap ada dan nonaktif, dapat %d", n)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatalf("up 00016 ketiga: %v", err)
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM ticket_categories t JOIN it_categories c ON c.id = t.it_category_id
		WHERE t.name IN ('Permintaan perangkat baru','Usulan sistem atau fitur baru','Perbaikan sistem') AND t.is_active AND c.is_active`); n != 3 {
		t.Fatalf("setelah up lagi, jenis & bidangnya harus aktif kembali, dapat %d", n)
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM it_categories WHERE is_active`); n != 7 {
		t.Fatalf("bidang aktif setelah up lagi = %d, harus 7", n)
	}
	if err := down00016(); err != nil {
		t.Fatalf("down 00016 keempat: %v", err)
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM it_categories WHERE name IN ('Administrasi & Inventaris','System Developer') AND NOT is_active`); n != 2 {
		t.Fatalf("down kembali menonaktifkan bidang yang diaktifkan ulang, dapat %d", n)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatalf("up 00016 terakhir: %v", err)
	}
}

func TestLaporPerBidangMigration(t *testing.T) {
	db := testutil.DB(t) // sudah Up, termasuk 00017
	ctx := context.Background()
	now := time.Now().UTC()

	// Tiap bidang aktif punya penjelasan untuk pelapor dan minimal satu jenis gangguan aktif.
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM it_categories WHERE is_active AND (reporter_help IS NULL OR reporter_help = '')`); n != 0 {
		t.Fatalf("%d bidang aktif belum punya penjelasan untuk pelapor", n)
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM it_categories c WHERE c.is_active
		AND NOT EXISTS (SELECT 1 FROM ticket_categories t WHERE t.it_category_id = c.id AND t.is_active)`); n != 0 {
		t.Fatalf("%d bidang aktif tanpa jenis gangguan", n)
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM ticket_categories t JOIN it_categories c ON c.id = t.it_category_id
		WHERE c.name = 'Mutu' AND t.is_active`); n != 3 {
		t.Fatalf("jenis gangguan Mutu = %d, harus 3", n)
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM ticket_categories WHERE name LIKE 'Lainnya (%' AND is_active`); n != 6 {
		t.Fatalf("jenis Lainnya per bidang = %d, harus 6", n)
	}
	var help string
	if err := db.QueryRow(`SELECT help_text FROM ticket_categories WHERE name = 'Lainnya'`).Scan(&help); err != nil || strings.ContainsRune(help, '—') {
		t.Fatalf("bantuan Lainnya = %q (%v)", help, err)
	}

	// Hanya satu QR global aktif.
	if _, err := db.Exec(`INSERT INTO qr_codes (token, type, created_at, updated_at) VALUES ('GLOBAL0000000000000001', 'GLOBAL', ?, ?)`, now, now); err != nil {
		t.Fatalf("QR global: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO qr_codes (token, type, created_at, updated_at) VALUES ('GLOBAL0000000000000002', 'GLOBAL', ?, ?)`, now, now); err == nil {
		t.Fatal("QR global aktif kedua harus ditolak")
	}
	var qrID int64
	_ = db.QueryRow(`SELECT id FROM qr_codes WHERE type = 'GLOBAL'`).Scan(&qrID)

	// Tiket dari QR global dengan jenis baru tidak boleh menggagalkan Down.
	if _, err := db.Exec(`INSERT INTO tickets (ticket_no, public_token_hash, qr_code_id, reporter_name, ticket_category_id,
		it_category_id, description, impact_level, affected_scope, priority, created_at, updated_at)
		SELECT 'TKT-UJI-17', UNHEX(SHA2('uji17', 256)), ?, 'Pelapor', id, it_category_id, 'uji', 1, 1, 'LOW', ?, ?
		  FROM ticket_categories WHERE name = 'Lainnya (ERM)'`, qrID, now, now); err != nil {
		t.Fatal(err)
	}

	mfs, _ := fs.Sub(sikat.MigrationsFS, "migrations")
	m, err := database.NewMigrator(db, mfs)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"00029", "00028", "00027", "00026", "00025", "00024", "00023", "00022", "00021", "00020", "00019", "00018", "00017"} {
		if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, want) {
			t.Fatalf("down %s: %s %v", want, got, err)
		}
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM qr_codes WHERE token LIKE 'GLOBAL%'`); n != 0 {
		t.Fatal("QR global harus terhapus setelah down")
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM tickets WHERE ticket_no = 'TKT-UJI-17' AND qr_code_id IS NULL`); n != 1 {
		t.Fatal("tiket dari QR global tetap ada tanpa rujukan QR")
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM ticket_categories WHERE name = 'Lainnya (ERM)' AND NOT is_active`); n != 1 {
		t.Fatal("jenis yang dirujuk tiket harus tetap ada dan nonaktif")
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM ticket_categories WHERE name = 'Lainnya (Mutu)'`); n != 0 {
		t.Fatal("jenis baru yang tidak dirujuk harus terhapus")
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatalf("up 00017 lagi: %v", err)
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM ticket_categories WHERE name LIKE 'Lainnya (%' AND is_active`); n != 6 {
		t.Fatalf("setelah up lagi, jenis Lainnya per bidang = %d, harus 6", n)
	}
	for _, want := range []string{"00029", "00028", "00027", "00026", "00025", "00024", "00023", "00022", "00021", "00020", "00019", "00018", "00017"} {
		if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, want) {
			t.Fatalf("down %s kedua: %s %v", want, got, err)
		}
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatalf("up 00017 terakhir: %v", err)
	}
}

func TestPegawaiDariSimrsMigration(t *testing.T) {
	db := testutil.DB(t) // sudah Up, termasuk 00018
	ctx := context.Background()
	now := time.Now().UTC()
	tableExists := func() bool {
		return testutil.Count(t, db, `SELECT COUNT(*) FROM information_schema.tables
			WHERE table_schema = DATABASE() AND table_name = 'employees'`) == 1
	}
	if tableExists() {
		t.Fatal("tabel employees harus sudah dihapus")
	}
	if _, err := db.Exec(`INSERT INTO external_id_mappings (source, entity_type, external_id, local_id, last_synced_at, created_at)
		VALUES ('CSV', 'EMPLOYEE', '1', 1, ?, ?)`, now, now); err == nil {
		t.Fatal("entity_type EMPLOYEE harus ditolak")
	}

	mfs, _ := fs.Sub(sikat.MigrationsFS, "migrations")
	m, err := database.NewMigrator(db, mfs)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"00029", "00028", "00027", "00026", "00025", "00024", "00023", "00022", "00021", "00020", "00019", "00018"} {
		if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, want) {
			t.Fatalf("down %s: %s %v", want, got, err)
		}
	}
	if !tableExists() || testutil.Count(t, db, `SELECT COUNT(*) FROM integration_configs WHERE entity_type = 'EMPLOYEE' AND provider = 'LOCAL'`) != 1 {
		t.Fatal("down membuat ulang tabel employees dan konfigurasi integrasinya")
	}

	// Data pegawai dan jejak impornya (termasuk impor yang merujuk log) tidak menggagalkan Up.
	uid := testutil.CreateUser(t, db, "admin", "ADMIN", "password-admin-123", false)
	for _, q := range []string{
		`INSERT INTO employees (nip, full_name, created_at, updated_at) VALUES ('1987', 'Ani', ?, ?)`,
		`INSERT INTO external_id_mappings (source, entity_type, external_id, local_id, last_synced_at, created_at)
			VALUES ('CSV', 'EMPLOYEE', '1987', LAST_INSERT_ID(), ?, ?)`,
		`INSERT INTO integration_sync_logs (config_id, entity_type, provider, trigger_type, status, started_at, finished_at)
			SELECT id, 'EMPLOYEE', 'CSV', 'MANUAL', 'SUCCESS', ?, ? FROM integration_configs WHERE entity_type = 'EMPLOYEE'`,
	} {
		if _, err := db.Exec(q, now, now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO integration_imports (entity_type, file_name, status, log_id, uploaded_by, created_at)
		SELECT 'EMPLOYEE', 'pegawai.csv', 'APPLIED', MAX(id), ?, ? FROM integration_sync_logs`, uid, now); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatalf("up 00018: %v", err)
	}
	if tableExists() {
		t.Fatal("up menghapus tabel employees")
	}
	for _, tbl := range []string{"integration_sync_logs", "external_id_mappings", "integration_imports"} {
		if n := testutil.Count(t, db, `SELECT COUNT(*) FROM `+tbl); n != 0 {
			t.Fatalf("%s masih berisi jejak pegawai", tbl)
		}
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM integration_configs`); n != 3 {
		t.Fatalf("konfigurasi integrasi = %d, harus 3 (unit, ruangan, perangkat)", n)
	}
}

func TestStokSparepartMigration(t *testing.T) {
	db := testutil.DB(t) // sudah Up, termasuk 00019
	ctx := context.Background()
	now := time.Now().UTC()
	column := func(name string) bool {
		return testutil.Count(t, db, `SELECT COUNT(*) FROM information_schema.columns
			WHERE table_schema = DATABASE() AND table_name = 'spare_parts' AND column_name = ?`, name) == 1
	}
	if column("default_unit_cost") || !column("stock") {
		t.Fatal("harga acuan harus sudah dihapus dan kolom stok ada")
	}
	if _, err := db.Exec(`INSERT INTO spare_parts (code, name, stock, created_at, updated_at) VALUES ('SPR-0001', 'PSU', 4.5, ?, ?)`, now, now); err != nil {
		t.Fatal(err)
	}

	mfs, _ := fs.Sub(sikat.MigrationsFS, "migrations")
	m, err := database.NewMigrator(db, mfs)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"00029", "00028", "00027", "00026", "00025", "00024", "00023", "00022", "00021", "00020", "00019"} {
		if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, want) {
			t.Fatalf("down %s: %s %v", want, got, err)
		}
	}
	if !column("default_unit_cost") || column("stock") {
		t.Fatal("down mengembalikan harga acuan dan menghapus stok")
	}
	if _, err := db.Exec(`UPDATE spare_parts SET default_unit_cost = 175000`); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatalf("up 00019 lagi: %v", err)
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM spare_parts WHERE code = 'SPR-0001' AND stock = 0`); n != 1 {
		t.Fatal("sparepart yang ada mulai dengan stok 0")
	}
}

func TestLisensiMigration(t *testing.T) {
	db := testutil.DB(t) // sudah Up, termasuk 00020
	ctx := context.Background()
	now := time.Now().UTC()
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM notification_preferences p JOIN roles r ON r.id = p.role_id
		WHERE p.event_type = 'LICENSE_EXPIRY' AND r.code = 'ADMIN' AND p.channel = 'PUSH'`); n != 1 {
		t.Fatal("admin menerima pengingat lisensi lewat push secara bawaan")
	}
	if _, err := db.Exec(`INSERT INTO licenses (code, name, started_at, expires_at, created_at, updated_at) VALUES ('LIS-001', 'X', '2027-01-01', '2026-01-01', ?, ?)`, now, now); err == nil {
		t.Fatal("tanggal berakhir sebelum mulai harus ditolak")
	}
	if _, err := db.Exec(`INSERT INTO licenses (code, name, expires_at, created_at, updated_at) VALUES ('LIS-001', 'Office', '2026-12-01', ?, ?)`, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO outbox_events (event_type, dedupe_key, status, available_at, created_at) VALUES ('LICENSE_EXPIRY', 'license:1:2026-12-01:7', 'DONE', ?, ?)`, now, now); err != nil {
		t.Fatal(err)
	}
	uid := testutil.CreateUser(t, db, "admin", "ADMIN", "password-admin-123", false)
	if _, err := db.Exec(`INSERT INTO notifications (user_id, event_id, event_type, title, body, push_body, url, channel, created_at)
		SELECT ?, id, event_type, 'Lisensi', '-', '-', '/', 'INBOX', ? FROM outbox_events WHERE event_type = 'LICENSE_EXPIRY'`, uid, now); err != nil {
		t.Fatal(err)
	}

	mfs, _ := fs.Sub(sikat.MigrationsFS, "migrations")
	m, err := database.NewMigrator(db, mfs)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"00029", "00028", "00027", "00026", "00025", "00024", "00023", "00022", "00021", "00020"} {
		if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, want) {
			t.Fatalf("down %s: %s %v", want, got, err)
		}
	}
	if testutil.Count(t, db, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'licenses'`) != 0 ||
		testutil.Count(t, db, `SELECT COUNT(*) FROM notification_preferences WHERE event_type = 'LICENSE_EXPIRY'`) != 0 ||
		testutil.Count(t, db, `SELECT COUNT(*) FROM outbox_events WHERE event_type = 'LICENSE_EXPIRY'`) != 0 {
		t.Fatal("down menghapus tabel lisensi, preferensi, dan notifikasinya")
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatalf("up 00020 lagi: %v", err)
	}
}

func TestKajianMigration(t *testing.T) {
	db := testutil.DB(t) // sudah Up, termasuk 00021
	ctx := context.Background()
	now := time.Now().UTC()
	mfs, _ := fs.Sub(sikat.MigrationsFS, "migrations")
	m, err := database.NewMigrator(db, mfs)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, "00029") {
		t.Fatalf("down 00029: %s %v", got, err)
	}
	if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, "00028") {
		t.Fatalf("down 00028: %s %v", got, err)
	}
	if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, "00027") {
		t.Fatalf("down 00027: %s %v", got, err)
	}
	if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, "00026") {
		t.Fatalf("down 00026: %s %v", got, err)
	}
	if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, "00025") { // kembali ke skema kajian 00021
		t.Fatalf("down 00025: %s %v", got, err)
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM notification_preferences p JOIN roles r ON r.id = p.role_id
		WHERE p.event_type = 'PROPOSAL_SUBMITTED' AND r.code = 'ADMIN' AND p.channel = 'PUSH'`); n != 1 {
		t.Fatal("admin menerima notifikasi kajian lewat push secara bawaan")
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM ticket_categories WHERE
		(name = 'Permintaan perangkat baru' AND proposal_kind = 'DEVICE') OR (name = 'Usulan sistem atau fitur baru' AND proposal_kind = 'SYSTEM')`); n != 2 ||
		testutil.Count(t, db, `SELECT COUNT(*) FROM ticket_categories WHERE proposal_kind IS NOT NULL`) != 2 {
		t.Fatal("hanya permintaan perangkat baru dan usulan sistem/fitur baru yang lewat kajian")
	}
	ins := `INSERT INTO proposals (public_token_hash, kind, title, summary, requester_name, file_key, file_name, file_mime, file_size, file_sha256,
		status, received_at, created_at, updated_at) VALUES (UNHEX(SHA2(?, 256)), 'DEVICE', 'Printer', '-', 'Sari', 'k.pdf', 'k.pdf', 'application/pdf', 1, UNHEX(SHA2('x', 256)), ?, ?, ?, ?)`
	if _, err := db.Exec(ins, "a", "RECEIVED", nil, now, now); err == nil {
		t.Fatal("status Diterima wajib punya waktu diterima")
	}
	if _, err := db.Exec(ins, "b", "SUBMITTED", nil, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO outbox_events (event_type, dedupe_key, status, available_at, created_at) VALUES ('PROPOSAL_SUBMITTED', 'proposal:1', 'DONE', ?, ?)`, now, now); err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"00024", "00023", "00022", "00021"} {
		if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, want) {
			t.Fatalf("down %s: %s %v", want, got, err)
		}
	}
	if testutil.Count(t, db, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'proposals'`) != 0 ||
		testutil.Count(t, db, `SELECT COUNT(*) FROM notification_preferences WHERE event_type = 'PROPOSAL_SUBMITTED'`) != 0 ||
		testutil.Count(t, db, `SELECT COUNT(*) FROM outbox_events WHERE event_type = 'PROPOSAL_SUBMITTED'`) != 0 ||
		testutil.Count(t, db, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'ticket_categories' AND column_name = 'proposal_kind'`) != 0 {
		t.Fatal("down menghapus tabel kajian, preferensi, dan notifikasinya")
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatalf("up 00021 lagi: %v", err)
	}
}

func TestRuanganSimrsMigration(t *testing.T) {
	db := testutil.DB(t) // sudah Up, termasuk 00022
	ctx := context.Background()
	now := time.Now().UTC()
	if testutil.Count(t, db, `SELECT COUNT(*) FROM integration_configs WHERE entity_type = 'ROOM' AND provider = 'SIMRS_API'
		AND is_enabled AND schedule_minutes = 60 AND conflict_policy = 'PREFER_SOURCE'`) != 1 {
		t.Fatal("ruangan bersumber API SIMRS tiap 60 menit")
	}
	res, err := db.Exec(`INSERT INTO departments (code, name, created_at, updated_at) VALUES ('UNT-001', 'Rawat Jalan', ?, ?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	dept, _ := res.LastInsertId()
	for _, sd := range []int{18, 73} { // dua departemen SIMRS boleh ke unit yang sama
		if _, err := db.Exec(`INSERT INTO simrs_department_units (simrs_department_id, department_id, updated_at) VALUES (?, ?, ?)`, sd, dept, now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO simrs_department_units (simrs_department_id, department_id, updated_at) VALUES (5, 999999, ?)`, now); err == nil {
		t.Fatal("unit pemetaan harus ada")
	}

	mfs, _ := fs.Sub(sikat.MigrationsFS, "migrations")
	m, err := database.NewMigrator(db, mfs)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"00029", "00028", "00027", "00026", "00025", "00024", "00023", "00022"} {
		if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, want) {
			t.Fatalf("down %s: %s %v", want, got, err)
		}
	}
	if testutil.Count(t, db, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'simrs_department_units'`) != 0 ||
		testutil.Count(t, db, `SELECT COUNT(*) FROM integration_configs WHERE entity_type = 'ROOM' AND provider = 'LOCAL' AND NOT is_enabled`) != 1 {
		t.Fatal("down menghapus pemetaan dan mengembalikan ruangan ke sumber lokal")
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatalf("up 00022 lagi: %v", err)
	}
}

func TestAmprahZoomMigration(t *testing.T) {
	db := testutil.DB(t) // sudah Up, termasuk 00023
	ctx := context.Background()
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM ticket_categories x JOIN it_categories c ON c.id = x.it_category_id
		WHERE x.name = 'Amprah link Zoom meeting' AND c.name = 'Pelayanan & Support' AND x.is_active AND x.default_priority = 'LOW'
		  AND x.sort_order < (SELECT y.sort_order FROM ticket_categories y WHERE y.name = 'Lainnya (Pelayanan & Support)')`); n != 1 {
		t.Fatal("amprah link Zoom ada di Pelayanan & Support, sebelum Lainnya")
	}
	mfs, _ := fs.Sub(sikat.MigrationsFS, "migrations")
	m, err := database.NewMigrator(db, mfs)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"00029", "00028", "00027", "00026", "00025", "00024", "00023"} {
		if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, want) {
			t.Fatalf("down %s: %s %v", want, got, err)
		}
	}
	if testutil.Count(t, db, `SELECT COUNT(*) FROM ticket_categories WHERE name = 'Amprah link Zoom meeting'`) != 0 {
		t.Fatal("down menghapus jenis yang belum dipakai")
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatalf("up 00023 lagi: %v", err)
	}
}

func TestFormPerJenisMigration(t *testing.T) {
	db := testutil.DB(t) // sudah Up, termasuk 00024
	ctx := context.Background()
	ask := func(name string) string {
		t.Helper()
		var i, r, s, a, f bool
		if err := db.QueryRow(`SELECT ask_impact, ask_replacement, ask_since, ask_asset, ask_photo FROM ticket_categories WHERE name = ?`, name).
			Scan(&i, &r, &s, &a, &f); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		out := ""
		for _, x := range []struct {
			on bool
			c  string
		}{{i, "I"}, {r, "R"}, {s, "S"}, {a, "A"}, {f, "F"}} {
			if x.on {
				out += x.c
			}
		}
		return out
	}
	for name, want := range map[string]string{
		"Komputer tidak menyala": "IRSAF", "Tidak bisa mencetak": "IRSAF", "Internet atau jaringan mati": "ISAF",
		"Amprah link Zoom meeting": "", "Pemindahan atau serah terima perangkat": "A", "SIMRS error atau tidak bisa dibuka": "ISF",
		"Penambahan atau perubahan form": "F", "Lupa password atau akun terkunci": "I", "Permintaan atau pencabutan hak akses": "",
		"Lainnya": "IRSAF",
	} {
		if got := ask(name); got != want {
			t.Errorf("%s: %q, ingin %q", name, got, want)
		}
	}
	mfs, _ := fs.Sub(sikat.MigrationsFS, "migrations")
	m, err := database.NewMigrator(db, mfs)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"00029", "00028", "00027", "00026", "00025", "00024"} {
		if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, want) {
			t.Fatalf("down %s: %s %v", want, got, err)
		}
	}
	if testutil.Count(t, db, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'ticket_categories' AND column_name LIKE 'ask\\_%'`) != 0 {
		t.Fatal("down menghapus kolom pertanyaan")
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatalf("up 00024 lagi: %v", err)
	}
}

func TestKepalaInstalasiMigration(t *testing.T) {
	db := testutil.DB(t) // sudah Up, termasuk 00025
	ctx := context.Background()
	now := time.Now().UTC()
	if testutil.Count(t, db, `SELECT COUNT(*) FROM roles WHERE code = 'HEAD' AND name = 'Kepala Instalasi IT'`) != 1 {
		t.Fatal("role Kepala Instalasi IT tersedia")
	}
	if testutil.Count(t, db, `SELECT COUNT(*) FROM notification_preferences p JOIN roles r ON r.id = p.role_id
		WHERE r.code = 'HEAD' AND p.channel = 'PUSH' AND p.event_type IN ('TICKET_CREATED', 'TICKET_CRITICAL', 'SLA_BREACH', 'TICKET_ASSIGNED')`) != 4 {
		t.Fatal("Kepala menerima push tiket baru (disaring), tiket kritis, SLA terlewati, dan tiket yang ditugaskan kepadanya")
	}
	if testutil.Count(t, db, `SELECT COUNT(*) FROM notification_preferences WHERE event_type = 'PROPOSAL_SUBMITTED'`) != 0 {
		t.Fatal("event kajian masuk tidak dipakai lagi")
	}
	var head, admin int64
	if err := db.QueryRow(`SELECT id FROM roles WHERE code = 'HEAD'`).Scan(&head); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT id FROM roles WHERE code = 'ADMIN'`).Scan(&admin); err != nil {
		t.Fatal(err)
	}
	res, err := db.Exec(`INSERT INTO users (role_id, username, full_name, password_hash, created_at, updated_at) VALUES (?, 'kepala', 'Kepala IT', 'x', ?, ?)`, head, now, now)
	if err != nil {
		t.Fatal(err)
	}
	uid, _ := res.LastInsertId()
	// Kajian baru: tanpa token/status, dicatat pembuatnya.
	if _, err := db.Exec(`INSERT INTO proposals (kind, title, summary, file_key, file_name, file_mime, file_size, file_sha256, created_by, created_at, updated_at)
		VALUES ('SYSTEM', 'Modul antrean', '-', 'k.pdf', 'k.pdf', 'application/pdf', 1, UNHEX(SHA2('x', 256)), ?, ?, ?)`, uid, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO proposals (kind, title, summary, ticket_id, file_key, file_name, file_mime, file_size, file_sha256, created_at, updated_at)
		VALUES ('SYSTEM', 'x', '-', 999999, 'k.pdf', 'k.pdf', 'application/pdf', 1, UNHEX(SHA2('x', 256)), ?, ?)`, now, now); err == nil {
		t.Fatal("tiket asal kajian harus ada")
	}

	mfs, _ := fs.Sub(sikat.MigrationsFS, "migrations")
	m, err := database.NewMigrator(db, mfs)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, "00029") {
		t.Fatalf("down 00029: %s %v", got, err)
	}
	if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, "00028") {
		t.Fatalf("down 00028: %s %v", got, err)
	}
	if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, "00027") {
		t.Fatalf("down 00027: %s %v", got, err)
	}
	if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, "00026") {
		t.Fatalf("down 00026: %s %v", got, err)
	}
	if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, "00025") {
		t.Fatalf("down 00025: %s %v", got, err)
	}
	if testutil.Count(t, db, `SELECT COUNT(*) FROM roles WHERE code = 'HEAD'`) != 0 ||
		testutil.Count(t, db, `SELECT COUNT(*) FROM users WHERE id = ? AND role_id = ?`, uid, admin) != 1 {
		t.Fatal("down menghapus role Kepala; penggunanya menjadi Admin IT")
	}
	if testutil.Count(t, db, `SELECT COUNT(*) FROM proposals WHERE status = 'RECEIVED' AND received_by = ? AND requester_name = ''`, uid) != 1 ||
		testutil.Count(t, db, `SELECT COUNT(*) FROM notification_preferences WHERE event_type = 'PROPOSAL_SUBMITTED'`) != 3 {
		t.Fatal("down: kajian dianggap sudah diterima, preferensi kajian masuk kembali")
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatalf("up 00025 lagi: %v", err)
	}
}

func TestRealisasiKajianMigration(t *testing.T) {
	db := testutil.DB(t) // sudah Up, termasuk 00026
	ctx := context.Background()
	now := time.Now().UTC()
	res, err := db.Exec(`INSERT INTO proposals (kind, title, summary, file_key, file_name, file_mime, file_size, file_sha256, created_at, updated_at)
		VALUES ('DEVICE', 'Printer', '-', 'k.pdf', 'k.pdf', 'application/pdf', 1, UNHEX(SHA2('x', 256)), ?, ?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := res.LastInsertId()
	if testutil.Count(t, db, `SELECT COUNT(*) FROM proposals WHERE id = ? AND realization = 'PLANNED'`, pid) != 1 {
		t.Fatal("kajian baru berstatus Belum terealisasi")
	}
	ins := `INSERT INTO proposal_items (proposal_id, name, qty, unit, received_qty, distributed_qty, created_at, updated_at) VALUES (?, 'Printer', ?, 'unit', ?, ?, ?, ?)`
	for _, bad := range [][3]int{{0, 0, 0}, {2, 3, 0}, {2, 1, 2}} {
		if _, err := db.Exec(ins, pid, bad[0], bad[1], bad[2], now, now); err == nil {
			t.Errorf("jumlah tidak valid diterima: %v", bad)
		}
	}
	if _, err := db.Exec(ins, pid, 2, 1, 1, now, now); err != nil {
		t.Fatal(err)
	}

	mfs, _ := fs.Sub(sikat.MigrationsFS, "migrations")
	m, err := database.NewMigrator(db, mfs)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, "00029") {
		t.Fatalf("down 00029: %s %v", got, err)
	}
	if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, "00028") {
		t.Fatalf("down 00028: %s %v", got, err)
	}
	if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, "00027") {
		t.Fatalf("down 00027: %s %v", got, err)
	}
	if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, "00026") {
		t.Fatalf("down 00026: %s %v", got, err)
	}
	if testutil.Count(t, db, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name IN ('proposal_items', 'proposal_item_logs')`) != 0 ||
		testutil.Count(t, db, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'proposals' AND column_name = 'realization'`) != 0 {
		t.Fatal("down menghapus rincian barang dan status realisasi")
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatalf("up 00026 lagi: %v", err)
	}
}

// Lampiran PDF diterima oleh constraint jenis file; Down mengembalikan batasan foto saja.
func TestLampiranPDFMigration(t *testing.T) {
	db := testutil.DB(t) // sudah Up, termasuk 00029
	ctx := context.Background()
	clause := func() string {
		var c string
		if err := db.QueryRow(`SELECT CHECK_CLAUSE FROM information_schema.CHECK_CONSTRAINTS
			WHERE CONSTRAINT_SCHEMA = DATABASE() AND CONSTRAINT_NAME = 'chk_attachments_mime'`).Scan(&c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	if c := clause(); !strings.Contains(c, "application/pdf") || !strings.Contains(c, "image/jpeg") {
		t.Fatalf("constraint menerima foto dan PDF: %s", c)
	}
	mfs, _ := fs.Sub(sikat.MigrationsFS, "migrations")
	m, err := database.NewMigrator(db, mfs)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, "00029") {
		t.Fatalf("down 00029: %s %v", got, err)
	}
	if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, "00028") {
		t.Fatalf("down 00028: %s %v", got, err)
	}
	if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, "00027") {
		t.Fatalf("down 00027: %s %v", got, err)
	}
	if c := clause(); strings.Contains(c, "application/pdf") || !strings.Contains(c, "image/webp") {
		t.Fatalf("setelah down hanya foto: %s", c)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatalf("up 00027 lagi: %v", err)
	}
}

// Tautan kajian: kolom link opsional; Down menghapus kolom.
func TestKajianLinkMigration(t *testing.T) {
	db := testutil.DB(t) // sudah Up, termasuk 00029
	ctx := context.Background()
	col := func() int {
		return testutil.Count(t, db, `SELECT COUNT(*) FROM information_schema.COLUMNS
			WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'proposals' AND COLUMN_NAME = 'link' AND IS_NULLABLE = 'YES'`)
	}
	if col() != 1 {
		t.Fatal("proposals.link ada dan boleh kosong")
	}
	mfs, _ := fs.Sub(sikat.MigrationsFS, "migrations")
	m, err := database.NewMigrator(db, mfs)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, "00029") {
		t.Fatalf("down 00029: %s %v", got, err)
	}
	if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, "00028") {
		t.Fatalf("down 00028: %s %v", got, err)
	}
	if col() != 0 {
		t.Fatal("setelah down kolom link terhapus")
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatalf("up 00028 lagi: %v", err)
	}
}

// Alasan tunda bawaan dipulihkan hanya bila tidak ada alasan aktif.
func TestAlasanTundaBawaanMigration(t *testing.T) {
	db := testutil.DB(t) // sudah Up, termasuk 00029
	ctx := context.Background()
	mfs, _ := fs.Sub(sikat.MigrationsFS, "migrations")
	m, err := database.NewMigrator(db, mfs)
	if err != nil {
		t.Fatal(err)
	}
	active := func() int { return testutil.Count(t, db, `SELECT COUNT(*) FROM pending_reasons WHERE is_active = TRUE`) }
	before := active()
	if got, err := m.Down(ctx); err != nil || !strings.HasPrefix(got, "00029") {
		t.Fatalf("down 00029: %s %v", got, err)
	}
	// Masih ada alasan aktif → Up tidak mengubah apa pun.
	if _, err := m.Up(ctx); err != nil || active() != before {
		t.Fatalf("up dengan alasan aktif tidak mengubah data: %d → %d %v", before, active(), err)
	}
	// Semua alasan nonaktif, satu alasan bawaan terhapus → dipulihkan dan ditambah.
	if _, err := m.Down(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE pending_reasons SET is_active = FALSE`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM pending_reasons WHERE label = 'Menunggu vendor'`); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatalf("up 00029: %v", err)
	}
	if n := active(); n != 5 {
		t.Fatalf("lima alasan bawaan aktif kembali, dapat %d", n)
	}
	var code string
	if err := db.QueryRow(`SELECT code FROM pending_reasons WHERE label = 'Menunggu vendor'`).Scan(&code); err != nil || code != "ALS-06" {
		t.Fatalf("alasan yang hilang ditambah dengan kode berikutnya: %q %v", code, err)
	}
	if testutil.Count(t, db, `SELECT COUNT(*) FROM pending_reasons WHERE label = 'Lainnya' AND requires_note`) != 1 {
		t.Fatal("Lainnya tetap wajib keterangan")
	}
}
