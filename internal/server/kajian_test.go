package server_test

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"sikat/internal/clock"
	"sikat/internal/server"
	"sikat/internal/testutil"
)

// Permintaan perangkat/sistem baru masuk sebagai tiket; Kepala Instalasi membuat kajian dari tiketnya.
func TestKajianFromRequestTicketOverHTTP(t *testing.T) {
	_, newClient, db := newAppDB(t, server.Deps{})
	qr := seedLocation(t, db)
	testutil.CreateUser(t, db, "kepala", "HEAD", "password-kepala-123", false)
	var deviceCat string
	if err := db.QueryRow(`SELECT id FROM ticket_categories WHERE name = 'Permintaan perangkat baru'`).Scan(&deviceCat); err != nil {
		t.Fatal(err)
	}

	pub := newClient()
	_, body := pub.get("/q/" + qr)
	if !strings.Contains(body, `name="ticket_category_id" value="`+deviceCat+`" class="sr-only" data-ask=""`) || strings.Contains(body, "/kajian") {
		t.Fatal("permintaan perangkat baru dipilih sebagai tiket biasa di form lapor, tanpa form kajian publik")
	}
	if resp, _ := pub.get("/q/" + qr + "/kajian"); resp.StatusCode == http.StatusOK {
		t.Fatal("form kajian publik sudah dihapus")
	}
	resp, _ := pub.postMultipart("/q/"+qr, map[string]string{"csrf_token": pub.token("/q/" + qr), "reporter_name": "Sari",
		"ticket_category_id": deviceCat, "description": "Printer label untuk tabung sampel\nButuh 2 unit"}, false)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Request.URL.Path, "/t/") {
		t.Fatalf("permintaan terkirim sebagai tiket: %d %s", resp.StatusCode, resp.Request.URL.Path)
	}
	var ticketID, ticketNo string
	if err := db.QueryRow(`SELECT id, ticket_no FROM tickets WHERE ticket_category_id = ? AND priority = 'LOW'`, deviceCat).Scan(&ticketID, &ticketNo); err != nil {
		t.Fatal("tiket permintaan berprioritas rendah: ", err)
	}

	admin := newClient()
	admin.login("admin", "password-admin-123")
	if resp, _ := admin.get("/app/kajian"); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("kajian hanya untuk Kepala Instalasi: %d", resp.StatusCode)
	}

	head := newClient()
	head.login("kepala", "password-kepala-123")
	_, body = head.get("/app/tickets/" + ticketID)
	if !strings.Contains(body, `href="/app/kajian/baru?tiket=`+ticketID+`"`) {
		t.Fatal("detail tiket permintaan menawarkan Buat kajian ke Kepala")
	}
	_, body = head.get("/app/kajian/baru?tiket=" + ticketID)
	for _, want := range []string{`name="ticket_id" value="` + ticketID + `"`, `value="DEVICE" class="sr-only" checked`,
		`value="Printer label untuk tabung sampel"`, `value="Sari"`, ticketNo, `name="item_name"`} {
		if !strings.Contains(body, want) {
			t.Errorf("form kajian dari tiket memuat %q", want)
		}
	}
	tok := head.token("/app/kajian/baru?tiket=" + ticketID)
	fields := map[string]string{"ticket_id": ticketID, "kind": "DEVICE", "title": "Printer label Laboratorium",
		"summary": "2 unit printer label", "requester_name": "Sari", "item_name": "Printer label", "item_qty": "2"}
	resp, body = head.postFile("/app/kajian", tok, fields, "document", "kajian.txt", []byte("teks biasa"))
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "Dokumen harus berupa PDF, Word") || !strings.Contains(body, ticketNo) ||
		!strings.Contains(body, `value="Printer label"`) {
		t.Fatalf("dokumen bukan PDF/Word/Excel ditolak, tiket asal dan rincian barang tetap tampil: %d", resp.StatusCode)
	}
	pdf := []byte("%PDF-1.7\nkajian printer label")
	resp, body = head.postFile("/app/kajian", tok, fields, "document", "Kajian Printer.pdf", pdf)
	if resp.Request.URL.Path != "/app/kajian/1" || !strings.Contains(body, "Kajian tersimpan sebagai arsip") || !strings.Contains(body, ticketNo) {
		t.Fatalf("simpan kajian → detail: %s", resp.Request.URL.Path)
	}
	if strings.Contains(body, "Terima kajian") || !strings.Contains(body, "Belum terealisasi") {
		t.Error("tanpa langkah terima: kajian langsung arsip, status realisasi Belum terealisasi")
	}
	resp, body = head.get("/app/kajian/1/dokumen")
	if resp.StatusCode != http.StatusOK || body != string(pdf) || resp.Header.Get("Content-Type") != "application/pdf" {
		t.Fatalf("unduh dokumen: %d", resp.StatusCode)
	}
	if _, body := head.get("/app/tickets/" + ticketID); !strings.Contains(body, `href="/app/kajian/1"`) {
		t.Error("detail tiket menautkan kajiannya")
	}
	if _, body := head.get("/app/kajian?q=" + ticketNo); !strings.Contains(body, "Printer label Laboratorium") {
		t.Error("kajian dapat dicari dari nomor tiket")
	}
	// Realisasi: 2 printer datang, lalu diserahkan ke Laboratorium → Selesai.
	today := time.Now().In(clock.Location).Format("2006-01-02")
	realize := func(c *client, kind, qty, note string) (*http.Response, string) {
		return c.post("/app/kajian/1/realisasi", url.Values{"csrf_token": {c.token("/app/kajian/1")}, "item_id": {"1"}, "kind": {kind},
			"qty": {qty}, "happened_on": {today}, "note": {note}})
	}
	if resp, _ := realize(admin, "RECEIVED", "2", ""); resp.StatusCode != http.StatusForbidden {
		t.Errorf("realisasi kajian hanya oleh Kepala: %d", resp.StatusCode)
	}
	if _, body := realize(head, "RECEIVED", "2", "BAST 01"); !strings.Contains(body, "Barang datang tercatat") || !strings.Contains(body, "Menunggu distribusi") {
		t.Error("semua barang datang → Menunggu distribusi")
	}
	if resp, body := realize(head, "DISTRIBUTED", "1", ""); resp.StatusCode != http.StatusUnprocessableEntity ||
		!strings.Contains(body, "isi unit dan nama penerima barang") || !strings.Contains(body, `value="DISTRIBUTED" class="sr-only" checked`) ||
		!strings.Contains(body, `name="qty" inputmode="numeric" value="1"`) {
		t.Errorf("penyerahan tanpa penerima ditolak di bawah isiannya, pilihan tetap: %d", resp.StatusCode)
	}
	if resp, body := realize(head, "DISTRIBUTED", "3", "Laboratorium"); resp.StatusCode != http.StatusUnprocessableEntity ||
		!strings.Contains(body, "hanya 2 unit yang sudah datang") || !strings.Contains(body, `value="Laboratorium"`) {
		t.Errorf("penyerahan melebihi barang datang ditolak, isian tetap: %d", resp.StatusCode)
	}
	if _, body := realize(head, "DISTRIBUTED", "2", "Laboratorium, diterima Sari"); !strings.Contains(body, "Penyerahan barang tercatat") ||
		!strings.Contains(body, `badge-selesai">Selesai`) || !strings.Contains(body, "Laboratorium, diterima Sari") {
		t.Error("semua barang diserahkan → kajian Selesai, riwayat tampil")
	}
	// Kajian tanpa tiket asal.
	tok = head.token("/app/kajian/baru")
	resp, _ = head.postFile("/app/kajian", tok, map[string]string{"kind": "SYSTEM", "title": "Modul antrean farmasi", "summary": "x"},
		"document", "kajian.pdf", pdf)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("kajian tanpa rincian barang ditolak: %d", resp.StatusCode)
	}
	resp, _ = head.postFile("/app/kajian", tok, map[string]string{"kind": "SYSTEM", "title": "Modul antrean farmasi", "summary": "x",
		"item_name": "Modul antrean farmasi", "item_qty": "1", "item_unit": "paket"}, "document", "kajian.pdf", pdf)
	if resp.Request.URL.Path != "/app/kajian/2" {
		t.Fatalf("kajian mandiri: %s", resp.Request.URL.Path)
	}
	if _, body := head.get("/app/kajian?status=DONE"); !strings.Contains(body, "Printer label Laboratorium") || strings.Contains(body, "Modul antrean farmasi") {
		t.Error("filter realisasi Selesai")
	}
	if _, body := head.get("/app/kajian?status=PLANNED"); strings.Contains(body, "Printer label Laboratorium") || !strings.Contains(body, "Modul antrean farmasi") {
		t.Error("filter realisasi Belum terealisasi")
	}
	// Beranda Kepala: kajian yang belum selesai, tiap baris menuju kajiannya; yang Selesai tidak tampil.
	if _, body := head.get("/app"); !strings.Contains(body, "Kajian belum selesai") || !strings.Contains(body, `href="/app/kajian/2#realisasi"`) ||
		strings.Contains(body, `href="/app/kajian/1#realisasi"`) || !strings.Contains(body, `href="/app/kajian?status=PLANNED"`) {
		t.Error("beranda menampilkan kajian belum selesai yang bisa diklik")
	}
	if _, body := admin.get("/app"); strings.Contains(body, "Kajian belum selesai") {
		t.Error("Admin IT tidak melihat kajian di beranda")
	}
	// Laporan kajian: satu baris per barang, filter status realisasi, rekap per unit, ekspor; khusus Kepala.
	if resp, body := head.get("/app/reports/kajian"); resp.StatusCode != http.StatusOK || !strings.Contains(body, `href="/app/kajian/1#realisasi"`) ||
		!strings.Contains(body, "Printer label (unit)") || !strings.Contains(body, "Modul antrean farmasi (paket)") {
		t.Errorf("laporan kajian: %d", resp.StatusCode)
	}
	if _, body := head.get("/app/reports/kajian?realisasi=PLANNED"); strings.Contains(body, `href="/app/kajian/1#realisasi"`) ||
		!strings.Contains(body, `href="/app/kajian/2#realisasi"`) || !strings.Contains(body, "Realisasi: Belum terealisasi") {
		t.Error("laporan kajian disaring menurut status realisasi")
	}
	if resp, body := head.get("/app/reports/kajian-unit"); resp.StatusCode != http.StatusOK || !strings.Contains(body, "Tanpa unit / seluruh rumah sakit") ||
		!strings.Contains(body, "66.7%") { // 2 dari 3 barang diserahkan
		t.Errorf("rekap kajian per unit: %d", resp.StatusCode)
	}
	if resp, _ := head.get("/app/reports/kajian?format=xlsx"); resp.StatusCode != http.StatusOK {
		t.Errorf("ekspor Excel laporan kajian: %d", resp.StatusCode)
	}
	if _, body := head.get("/app/reports"); !strings.Contains(body, `href="/app/reports/kajian"`) {
		t.Error("daftar laporan Kepala memuat laporan kajian")
	}
	if resp, _ := admin.get("/app/reports/kajian"); resp.StatusCode != http.StatusForbidden {
		t.Errorf("laporan kajian khusus Kepala: %d", resp.StatusCode)
	}
	if _, body := admin.get("/app/reports"); strings.Contains(body, `href="/app/reports/kajian"`) {
		t.Error("Admin IT tidak melihat laporan kajian di daftar")
	}

	// Unit pengusul yang belum diisi dapat ditambahkan / diubah dari detail kajian.
	var lab string
	if err := db.QueryRow(`SELECT id FROM departments WHERE code = 'LAB'`).Scan(&lab); err != nil {
		t.Fatal(err)
	}
	if _, body := head.get("/app/kajian/2"); !strings.Contains(body, "Belum diisi / seluruh rumah sakit") || !strings.Contains(body, "Tambah unit") ||
		!strings.Contains(body, `action="/app/kajian/2/unit"`) {
		t.Fatal("kajian tanpa unit menampilkan form Tambah unit")
	}
	unit := func(c *client, v string) (*http.Response, string) {
		return c.post("/app/kajian/2/unit", url.Values{"csrf_token": {c.token("/app/kajian/2")}, "department_id": {v}})
	}
	if resp, body := unit(head, "999999"); resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "Unit tidak ditemukan") ||
		!strings.Contains(body, "Unit belum tersimpan") {
		t.Errorf("unit tidak valid ditolak dengan pesan: %d", resp.StatusCode)
	}
	resp, body = unit(head, lab)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "Unit pengusul disimpan") || !strings.Contains(body, "Ubah unit") ||
		!strings.Contains(body, `<option value="`+lab+`" selected>Laboratorium</option>`) {
		t.Fatalf("unit pengusul tersimpan: %d", resp.StatusCode)
	}
	if _, body := head.get("/app/reports/kajian-unit"); !strings.Contains(body, "Laboratorium") {
		t.Error("rekap kajian per unit memakai unit yang baru diisi")
	}
	if testutil.Count(t, db, `SELECT COUNT(*) FROM audit_logs WHERE action = 'proposal.unit_change' AND entity_id = 2`) != 1 {
		t.Error("perubahan unit tercatat di jejak audit")
	}
	if resp, body := unit(head, ""); resp.StatusCode != http.StatusOK || !strings.Contains(body, "Belum diisi / seluruh rumah sakit") {
		t.Errorf("unit dapat dikosongkan kembali: %d", resp.StatusCode)
	}
	if resp, _ := admin.post("/app/kajian/2/unit", url.Values{"csrf_token": {admin.token("/app")}, "department_id": {lab}}); resp.StatusCode != http.StatusForbidden {
		t.Errorf("Admin IT tidak dapat mengubah unit kajian: %d", resp.StatusCode)
	}

	// Tautan kajian: opsional, http/https, dapat diubah atau dihapus; perubahan diaudit.
	link := func(c *client, v string) (*http.Response, string) {
		return c.post("/app/kajian/2/link", url.Values{"csrf_token": {c.token("/app/kajian/2")}, "link": {v}})
	}
	if _, body := head.get("/app/kajian/2"); !strings.Contains(body, "Belum ada tautan") || !strings.Contains(body, `action="/app/kajian/2/link"`) {
		t.Fatal("kajian tanpa tautan menampilkan form Tambah tautan")
	}
	if resp, body := link(head, "javascript:alert(1)"); resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "Isi tautan lengkap") {
		t.Errorf("tautan selain http/https ditolak: %d", resp.StatusCode)
	}
	resp, body = link(head, "drive.google.com/file/d/abc")
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "Tautan kajian disimpan") ||
		!strings.Contains(body, `href="https://drive.google.com/file/d/abc" target="_blank" rel="noopener noreferrer"`) {
		t.Fatalf("tautan tersimpan (https ditambahkan otomatis) dan tampil sebagai link: %d", resp.StatusCode)
	}
	if resp, body := link(head, ""); resp.StatusCode != http.StatusOK || !strings.Contains(body, "Belum ada tautan") {
		t.Errorf("tautan dapat dihapus: %d", resp.StatusCode)
	}
	if testutil.Count(t, db, `SELECT COUNT(*) FROM audit_logs WHERE action = 'proposal.link_change' AND entity_id = 2`) != 2 {
		t.Error("perubahan tautan tercatat di jejak audit")
	}
	if resp, _ := admin.post("/app/kajian/2/link", url.Values{"csrf_token": {admin.token("/app")}, "link": {"https://x.test"}}); resp.StatusCode != http.StatusForbidden {
		t.Errorf("Admin IT tidak dapat mengubah tautan kajian: %d", resp.StatusCode)
	}
}

// Kepala Instalasi membuka semua fitur: memantau dan mengerjakan tiket, mencatat kegiatan, dan mengelola sistem.
func TestKepalaInstalasiAccess(t *testing.T) {
	_, newClient, db := newAppDB(t, server.Deps{})
	testutil.CreateUser(t, db, "kepala", "HEAD", "password-kepala-123", false)
	head := newClient()
	head.login("kepala", "password-kepala-123")
	for path, want := range map[string]int{
		"/app/tickets": 200, "/app/activities": 200, "/app/reports/bulanan": 200, "/app/sla": 200, "/app/kajian": 200,
		"/app/users": 200, "/app/master/departments": 200, "/app/settings": 200, "/app/backups": 200, "/app/audit": 200,
		"/app/activities/new": 200, "/app/tickets/new": 200, "/app/maintenance/alerts": 200,
	} {
		if resp, _ := head.get(path); resp.StatusCode != want {
			t.Errorf("%s: %d, ingin %d", path, resp.StatusCode, want)
		}
	}
	// Kepala dapat mengambil dan mengerjakan tiket.
	token := seedLocation(t, db)
	pelapor := newClient()
	pelapor.postMultipart("/q/"+token, map[string]string{
		"csrf_token": pelapor.token("/q/" + token), "reporter_name": "Ani", "ticket_category_id": categoryID(t, db),
		"description": "Printer ruang Kepala macet", "impact_level": "1", "affected_scope": "1",
	}, false)
	_, body := head.get("/app/tickets")
	m := regexp.MustCompile(`/app/tickets/(\d+)/claim`).FindStringSubmatch(body)
	if m == nil {
		t.Fatal("antrean Kepala menampilkan tombol Ambil")
	}
	base := "/app/tickets/" + m[1]
	tok := head.token(base)
	head.post(base+"/claim", url.Values{"csrf_token": {tok}})
	head.post(base+"/start", url.Values{"csrf_token": {tok}})
	if _, body := head.get(base); !strings.Contains(body, "Selesaikan tiket") {
		t.Error("Kepala mengambil dan mulai mengerjakan tiket")
	}
	_, body = head.get("/app/activities")
	if !strings.Contains(body, `href="/app/activities/new"`) || !strings.Contains(body, `name="user_id"`) {
		t.Error("Kepala melihat kegiatan semua petugas dan dapat mencatat kegiatan")
	}
	var typeID, itID string
	if err := db.QueryRow(`SELECT id FROM activity_types WHERE is_active = TRUE ORDER BY id LIMIT 1`).Scan(&typeID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT id FROM it_categories WHERE name = 'ERM'`).Scan(&itID); err != nil {
		t.Fatal(err)
	}
	resp, body := head.post("/app/activities", url.Values{"csrf_token": {head.token("/app/activities/new")}, "activity_type_id": {typeID}, "it_category_id": {itID},
		"title": {"Rapat evaluasi Instalasi IT"}, "status": {"DONE"}, "result": {"Program kerja disepakati"},
		"started_at": {"2026-01-05T09:00"}, "ended_at": {"2026-01-05T10:00"}})
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "Rapat evaluasi Instalasi IT") || !strings.Contains(body, `/edit"`) {
		t.Fatalf("Kepala mencatat kegiatan dan menjadi pelaksana utama: %d %s", resp.StatusCode, resp.Request.URL.Path)
	}
	// Beranda: kegiatan direncanakan/berlangsung bisa diklik; yang selesai tidak tampil.
	resp, _ = head.post("/app/activities", url.Values{"csrf_token": {head.token("/app/activities/new")}, "activity_type_id": {typeID}, "it_category_id": {itID},
		"title": {"Instalasi jaringan gedung baru"}, "status": {"PLANNED"}, "activity_date": {"2026-01-20"}})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("kegiatan direncanakan: %d", resp.StatusCode)
	}
	planned := strings.TrimPrefix(resp.Request.URL.Path, "/app/activities/")
	if _, body := head.get("/app"); !strings.Contains(body, "Kegiatan berjalan") || !strings.Contains(body, `href="/app/activities/`+planned+`"`) ||
		strings.Contains(body, "Rapat evaluasi Instalasi IT") || !strings.Contains(body, `href="/app/activities?status=IN_PROGRESS"`) {
		t.Error("beranda menampilkan kegiatan direncanakan yang bisa diklik, tanpa kegiatan selesai")
	}
	// Daftar kegiatan menampilkan semua kegiatan; filter bulan hanya bila dipilih.
	if _, body := head.get("/app/activities"); !strings.Contains(body, "Rapat evaluasi Instalasi IT") {
		t.Error("tanpa filter: kegiatan bulan lain tetap tampil")
	}
	if _, body := head.get("/app/activities?bulan=2026-02"); strings.Contains(body, "Rapat evaluasi Instalasi IT") || !strings.Contains(body, "cocok dengan filter") {
		t.Error("filter bulan diterapkan setelah dipilih")
	}
	if _, body := head.get("/app/activities?bulan=2026-01"); !strings.Contains(body, "Rapat evaluasi Instalasi IT") {
		t.Error("filter bulan Januari memuat kegiatannya")
	}
	_, body = head.get("/app")
	if !strings.Contains(body, "Ringkasan seluruh bidang") || !strings.Contains(body, `href="/app/activities"`) {
		t.Error("beranda Kepala: ringkasan seluruh bidang dan menu Kegiatan")
	}
	// Role yang ditambahkan manual di database (tanpa hak akses) tidak ditawarkan.
	if _, err := db.Exec(`INSERT INTO roles (code, name, is_system, created_at, updated_at) VALUES ('SUPERADMIN', 'Superadmin', TRUE, UTC_TIMESTAMP(3), UTC_TIMESTAMP(3))`); err != nil {
		t.Fatal(err)
	}
	_, body = head.get("/app/users/new")
	if !strings.Contains(body, "Kepala Instalasi IT") || strings.Contains(body, "Superadmin") {
		t.Error("pilihan role: Kepala Instalasi IT ada, role tak dikenal tidak")
	}
}
