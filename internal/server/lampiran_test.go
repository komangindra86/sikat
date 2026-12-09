package server_test

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"sikat/internal/server"
)

const pdfUji = "%PDF-1.4\n1 0 obj << /Type /Catalog >> endobj\ntrailer << /Root 1 0 R >>\n%%EOF\n"

// postLampiran mengirim form multipart dengan satu file di field "photos".
func (c *client) postLampiran(path string, fields map[string]string, name, data string) (*http.Response, string) {
	c.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	fw, _ := mw.CreateFormFile("photos", name)
	_, _ = fw.Write([]byte(data))
	mw.Close()
	req, _ := http.NewRequest("POST", c.base+path, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	b := new(bytes.Buffer)
	_, _ = b.ReadFrom(resp.Body)
	return resp, b.String()
}

// Pelapor dapat melampirkan PDF; petugas menyelesaikan dengan teks berformat yang
// tampil utuh (baris baru dipertahankan) dan bisa disalin di halaman pelapor.
func TestLampiranPDFDanSalinPenyelesaian(t *testing.T) {
	_, newClient, db := newAppDB(t, server.Deps{})
	token := seedLocation(t, db)
	cat := categoryID(t, db)

	pelapor := newClient()
	if _, body := pelapor.get("/q/" + token); !strings.Contains(body, "application/pdf") || !strings.Contains(body, "Foto atau PDF") {
		t.Fatal("form lapor menerima PDF")
	}
	fields := map[string]string{
		"csrf_token": pelapor.token("/q/" + token), "reporter_name": "Ani", "ticket_category_id": cat,
		"description": "Nota dinas permintaan terlampir", "impact_level": "1", "affected_scope": "1",
	}
	resp, body := pelapor.postLampiran("/q/"+token, fields, "nota-dinas.pdf", pdfUji)
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Request.URL.Path, "/t/") {
		t.Fatalf("laporan dengan PDF terkirim: %d %s", resp.StatusCode, resp.Request.URL)
	}
	trackPath := resp.Request.URL.Path
	link := regexp.MustCompile(`/t/[^"]+/foto/\d+`).FindString(body)
	if link == "" || !strings.Contains(body, "nota-dinas.pdf") || strings.Contains(body, `<img src="`+link) {
		t.Fatal("PDF tampil sebagai kartu dokumen (bukan gambar) di halaman pelapor")
	}
	if resp, got := pelapor.get(link); resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/pdf" || got != pdfUji {
		t.Fatalf("PDF tersaji utuh: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	// File berekstensi .pdf yang isinya bukan PDF ditolak.
	fields["csrf_token"] = pelapor.token("/q/" + token)
	if resp, body := pelapor.postLampiran("/q/"+token, fields, "palsu.pdf", "<html>bukan pdf</html>"); resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "atau PDF") {
		t.Fatalf("file palsu ditolak: %d", resp.StatusCode)
	}

	tech := newClient()
	tech.login("budi", "password-budi-123")
	_, body = tech.get("/app/tickets")
	m := regexp.MustCompile(`/app/tickets/(\d+)/claim`).FindStringSubmatch(body)
	if m == nil {
		t.Fatal("tiket ada di antrean")
	}
	base := "/app/tickets/" + m[1]
	tok := tech.token(base)
	tech.post(base+"/claim", url.Values{"csrf_token": {tok}})
	tech.post(base+"/start", url.Values{"csrf_token": {tok}})
	if _, body := tech.get(base); !strings.Contains(body, "nota-dinas.pdf") || !strings.Contains(body, "Unggah lampiran") {
		t.Error("detail tiket menampilkan lampiran PDF dan tombol Unggah lampiran")
	}
	// Petugas melampirkan PDF berita acara.
	if resp, _ := tech.postLampiran(base+"/photos", map[string]string{"csrf_token": tok, "visible_to_reporter": "1"}, "berita-acara.pdf", pdfUji); resp.StatusCode != 200 {
		t.Fatalf("petugas mengunggah PDF: %d", resp.StatusCode)
	}
	action := "Ganti kabel LAN:\n  - port 3 ke switch lantai 2\n  - uji ping 100%\n\nPrinter normal kembali."
	tech.post(base+"/resolve", url.Values{"csrf_token": {tok}, "resolution_action": {action}, "resolution_result": {"FIXED"}})
	_, body = tech.get(base)
	if !strings.Contains(body, `id="penyelesaian-teks" class="whitespace-pre-wrap break-words">`+"Ganti kabel LAN:\n  - port 3") || !strings.Contains(body, `data-copy="#penyelesaian-teks"`) {
		t.Error("penyelesaian di detail tiket tampil berformat dan bisa disalin")
	}

	_, body = pelapor.get(trackPath)
	if !strings.Contains(body, "Tindakan petugas") || !strings.Contains(body, `data-copy="#tindakan-teks"`) ||
		!strings.Contains(body, "  - uji ping 100%\n\nPrinter normal kembali.") || !strings.Contains(body, "whitespace-pre-wrap") {
		t.Error("halaman pelapor: tindakan petugas berformat dengan tombol Salin")
	}
	if !strings.Contains(body, "berita-acara.pdf") {
		t.Error("PDF petugas yang ditandai tampil ke pelapor")
	}
	// Setelah pelapor mengonfirmasi (tiket ditutup), tindakan petugas tetap terlihat.
	pelapor.post(trackPath+"/konfirmasi", url.Values{"csrf_token": {pelapor.token(trackPath)}, "ok": {"1"}})
	if _, body := pelapor.get(trackPath); !strings.Contains(body, "Tindakan petugas") || !strings.Contains(body, "Printer normal kembali.") || strings.Contains(body, "Apakah masalah sudah teratasi") {
		t.Error("tiket ditutup: tindakan petugas tetap tampil, kartu konfirmasi tidak")
	}
}

// Kegiatan menerima lampiran PDF; kegiatan tanpa unit menampilkan tautan Tambah unit.
func TestKegiatanLampiranPDFDanTambahUnit(t *testing.T) {
	_, newClient, db := newAppDB(t, server.Deps{})
	tech := newClient()
	tech.login("budi", "password-budi-123")
	var typeID, itID string
	if err := db.QueryRow(`SELECT id FROM activity_types WHERE is_active = TRUE ORDER BY id LIMIT 1`).Scan(&typeID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT id FROM it_categories ORDER BY id LIMIT 1`).Scan(&itID); err != nil {
		t.Fatal(err)
	}
	resp, body := tech.post("/app/activities", url.Values{"csrf_token": {tech.token("/app/activities/new")}, "activity_type_id": {typeID}, "it_category_id": {itID},
		"title": {"Pengadaan router"}, "status": {"PLANNED"}, "activity_date": {"2026-12-09"}})
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Request.URL.Path, "/app/activities/") {
		t.Fatalf("kegiatan tersimpan: %d", resp.StatusCode)
	}
	path := resp.Request.URL.Path
	if !strings.Contains(body, `href="`+path+`/edit#department_id">Tambah unit</a>`) {
		t.Error("kegiatan tanpa unit menampilkan tautan Tambah unit ke form ubah")
	}
	if !strings.Contains(body, "application/pdf") {
		t.Error("unggahan kegiatan menerima PDF")
	}
	resp, body = tech.postLampiran(path+"/photos", map[string]string{"csrf_token": tech.token(path)}, "penawaran harga.pdf", pdfUji)
	if resp.StatusCode != 200 || !strings.Contains(body, "Lampiran ditambahkan") || !strings.Contains(body, "penawaran harga.pdf") {
		t.Fatalf("PDF kegiatan terunggah dan tampil dengan namanya: %d", resp.StatusCode)
	}
	link := regexp.MustCompile(`/app/activities/attachments/\d+`).FindString(body)
	if resp, got := tech.get(link); resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/pdf" || got != pdfUji {
		t.Fatalf("PDF kegiatan tersaji: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if resp, body := tech.postLampiran(path+"/photos", map[string]string{"csrf_token": tech.token(path)}, "x.pdf", "MZ bukan pdf"); !strings.Contains(body, "ditolak") {
		t.Fatalf("file bukan foto/PDF ditolak: %d", resp.StatusCode)
	}
	// Setelah unit diisi, tautan Tambah unit hilang.
	seedLocation(t, db)
	var dept string
	if err := db.QueryRow(`SELECT id FROM departments WHERE is_active = TRUE ORDER BY id LIMIT 1`).Scan(&dept); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE internal_activities SET department_id = ? WHERE id = ?`, dept, strings.TrimPrefix(path, "/app/activities/")); err != nil {
		t.Fatal(err)
	}
	if _, body := tech.get(path); strings.Contains(body, "Tambah unit") {
		t.Error("unit sudah diisi: tautan Tambah unit tidak tampil")
	}
}
