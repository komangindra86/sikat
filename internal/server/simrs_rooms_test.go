package server_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"sikat/internal/server"
	"sikat/internal/simrs"
	"sikat/internal/testutil"
)

type fakeRuang []simrs.Ruang

func (f fakeRuang) Rooms(context.Context) ([]simrs.Ruang, error) { return f, nil }

func TestSimrsRoomsPageOverHTTP(t *testing.T) {
	_, newClient, db := newAppDB(t, server.Deps{SimrsRooms: fakeRuang{
		{ID: 361, Nama: "IGD", DepartemenID: 9}, {ID: 210, Nama: "POLI KULIT", DepartemenID: 18}, {ID: 200, Nama: "POLI GIGI", DepartemenID: 18},
	}})
	tech := newClient()
	tech.login("budi", "password-budi-123")
	if resp, _ := tech.get("/app/integrations/simrs-ruangan"); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("petugas tidak mengatur pemetaan: %d", resp.StatusCode)
	}

	admin := newClient()
	admin.login("admin", "password-admin-123")
	// Master ruangan dari SIMRS: tidak bisa ditambah manual.
	_, body := admin.get("/app/master/rooms")
	if strings.Contains(body, `href="/app/master/rooms/new"`) || !strings.Contains(body, "Ruangan diambil dari SIMRS") ||
		!strings.Contains(body, `href="/app/integrations/simrs-ruangan"`) {
		t.Fatal("daftar ruangan menautkan ke halaman SIMRS dan tanpa tombol tambah")
	}
	if resp, _ := admin.get("/app/master/rooms/new"); resp.Request.URL.Path != "/app/master/rooms" {
		t.Fatalf("form tambah ruangan dialihkan, di %s", resp.Request.URL.Path)
	}

	resp, body := admin.get("/app/integrations/simrs-ruangan")
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "Departemen SIMRS 9") || !strings.Contains(body, "Departemen SIMRS 18") ||
		!strings.Contains(body, "POLI GIGI, POLI KULIT") {
		t.Fatalf("halaman pemetaan menampilkan departemen & ruangannya: %d", resp.StatusCode)
	}
	tok := admin.token("/app/integrations/simrs-ruangan")
	resp, body = admin.post("/app/integrations/simrs-ruangan", url.Values{"csrf_token": {tok}, "new_9": {"Instalasi Gawat Darurat"}, "unit_18": {""}})
	if resp.Request.URL.Path != "/app/integrations/simrs-ruangan" || !strings.Contains(body, "1 ditambah") {
		t.Fatalf("simpan pemetaan lalu sinkron: %s", resp.Request.URL.Path)
	}
	if testutil.Count(t, db, `SELECT COUNT(*) FROM rooms WHERE source = 'SIMRS'`) != 1 {
		t.Fatal("hanya ruangan departemen terpetakan yang diambil")
	}
	if _, body := admin.get("/app"); !strings.Contains(body, "Ruangan diambil dari API SIMRS") {
		t.Error("status sistem di dashboard admin menyebut sinkron ruangan SIMRS")
	}

	// Ruangan dari SIMRS: unit & nama terkunci, gedung/lantai bisa diisi.
	var id string
	if err := db.QueryRow(`SELECT id FROM rooms WHERE code = 'SIMRS-361'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	_, body = admin.get("/app/master/rooms/" + id + "/edit")
	if !strings.Contains(body, "Data ini diambil dari SIMRS") || strings.Contains(body, `name="name"`) || strings.Contains(body, `name="department_id"`) {
		t.Fatal("nama & unit ruangan SIMRS terkunci di form")
	}
	tok = admin.token("/app/master/rooms/" + id + "/edit")
	admin.post("/app/master/rooms/"+id, url.Values{"csrf_token": {tok}, "name": {"Diganti"}, "location_note": {"Lantai 1"}})
	if testutil.Count(t, db, `SELECT COUNT(*) FROM rooms WHERE id = ? AND name = 'IGD' AND location_note = 'Lantai 1'`, id) != 1 {
		t.Fatal("nama tetap mengikuti SIMRS; gedung/lantai tersimpan")
	}
}
