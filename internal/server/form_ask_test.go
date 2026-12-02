package server_test

import (
	"net/http"
	"strings"
	"testing"

	"sikat/internal/server"
	"sikat/internal/testutil"
)

// Form lapor hanya menanyakan pertanyaan yang berkaitan dengan jenis masalah.
func TestReportFormAsksPerCategory(t *testing.T) {
	_, newClient, db := newAppDB(t, server.Deps{})
	qr := seedLocation(t, db)
	var zoom, printer string
	if err := db.QueryRow(`SELECT id FROM ticket_categories WHERE name = 'Amprah link Zoom meeting'`).Scan(&zoom); err != nil {
		t.Fatal(err)
	}
	printer = categoryID(t, db)

	pub := newClient()
	_, body := pub.get("/q/" + qr)
	for _, want := range []string{
		`value="` + zoom + `" class="sr-only" data-ask=""`,
		`value="` + printer + `" class="sr-only" data-ask="impact replacement since asset photo"`,
		`data-ask-field="impact"`, `data-ask-field="photo"`, `data-text-off="Jelaskan permintaannya"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("form lapor memuat %q", want)
		}
	}

	// Amprah Zoom: tanpa dampak/terdampak tetap terkirim; nilai kiriman tersembunyi diabaikan.
	resp, body := pub.postMultipart("/q/"+qr, map[string]string{"csrf_token": pub.token("/q/" + qr), "reporter_name": "Sari",
		"ticket_category_id": zoom, "description": "Link Zoom rapat komite medis, Kamis 5 Desember 10.00-12.00",
		"replacement_available": "NO", "incident_started": "1d"}, true)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Request.URL.Path, "/t/") {
		t.Fatalf("amprah Zoom tanpa pertanyaan dampak harus terkirim: %d %s", resp.StatusCode, resp.Request.URL.Path)
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM tickets WHERE ticket_category_id = ? AND impact_level = 0 AND affected_scope = 1
		AND replacement_available = 'UNKNOWN' AND incident_started_at IS NULL AND priority = 'LOW'`, zoom); n != 1 {
		t.Fatal("permintaan layanan: dampak 0, terdampak 1, prioritas rendah")
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM attachments a JOIN tickets t ON t.id = a.ticket_id WHERE t.ticket_category_id = ?`, zoom); n != 0 {
		t.Fatal("foto diabaikan untuk jenis yang tidak meminta foto")
	}

	// Gangguan perangkat tetap wajib mengisi dampak.
	resp, body = pub.postMultipart("/q/"+qr, map[string]string{"csrf_token": pub.token("/q/" + qr), "reporter_name": "Sari",
		"ticket_category_id": printer, "description": "Printer macet total"}, false)
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "Pilih dampak terhadap pelayanan.") {
		t.Fatalf("gangguan perangkat wajib mengisi dampak: %d", resp.StatusCode)
	}

	// Form Catat tiket petugas memakai pemetaan yang sama.
	tech := newClient()
	tech.login("budi", "password-budi-123")
	if _, body := tech.get("/app/tickets/new"); !strings.Contains(body, `value="`+zoom+`" data-ask=""`) || !strings.Contains(body, `data-ask-field="impact replacement since"`) {
		t.Error("form Catat tiket menyesuaikan jenis gangguan")
	}
}
