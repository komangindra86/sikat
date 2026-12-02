package integration_test

import (
	"context"
	"testing"

	"sikat/internal/integration"
	"sikat/internal/simrs"
	"sikat/internal/testutil"
)

type fakeRuang struct{ rooms []simrs.Ruang }

func (f *fakeRuang) Rooms(context.Context) ([]simrs.Ruang, error) { return f.rooms, nil }

func TestSimrsRoomsSyncWithDepartmentMap(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	admin := testutil.CreateUser(t, f.db, "admin", "ADMIN", "password-admin-123", false)
	now := f.clk.Now()
	res, err := f.db.Exec(`INSERT INTO departments (code, name, created_at, updated_at) VALUES ('IGD', 'Instalasi Gawat Darurat', ?, ?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	igd, _ := res.LastInsertId()
	// Ruangan lokal lama (punya QR/tiket) bernama sama dengan ruangan SIMRS → ditautkan, bukan dobel.
	res, err = f.db.Exec(`INSERT INTO rooms (department_id, code, name, location_note, created_at, updated_at) VALUES (?, 'RNG-0001', 'IGD', 'Lantai 1', ?, ?)`, igd, now, now)
	if err != nil {
		t.Fatal(err)
	}
	localIGD, _ := res.LastInsertId()

	src := &fakeRuang{rooms: []simrs.Ruang{
		{ID: 361, Nama: "IGD", DepartemenID: 9}, {ID: 362, Nama: "RUANG VK - IGD", DepartemenID: 9},
		{ID: 210, Nama: "POLI KULIT", DepartemenID: 18}, {ID: 200, Nama: "POLI GIGI", DepartemenID: 18},
		{ID: 501, Nama: "DIKLAT", DepartemenID: 21}, {ID: 502, Nama: "Diklat", DepartemenID: 19},
	}}
	svc := integration.NewService(f.db, f.clk, nil)
	svc.RegisterProvider(integration.SimrsAPI{Ruang: src})
	if !svc.RoomsFromSimrs(ctx) {
		t.Fatal("migrasi 00022 menjadikan ruangan bersumber API SIMRS")
	}

	// Belum ada pemetaan: semua ruangan dilewati (bukan galat).
	sync := func() integration.LogEntry {
		t.Helper()
		id, err := svc.Sync(ctx, integration.EntityRoom, "MANUAL", admin)
		if err != nil {
			t.Fatal(err)
		}
		l, err := svc.Log(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	if l := sync(); l.Inserted != 0 || l.Failed != 0 || l.Status != "SUCCESS" {
		t.Fatalf("tanpa pemetaan tidak ada yang diambil: %+v", l)
	}

	depts, err := svc.SimrsDepartments(ctx, src)
	if err != nil || len(depts) != 4 || depts[0].ID != 9 || len(depts[0].Rooms) != 2 || depts[0].Mapped() {
		t.Fatalf("departemen SIMRS dikelompokkan: %+v %v", depts, err)
	}

	// Dept 9 → unit IGD; dept 18 → unit baru "Rawat Jalan"; dept 19 & 21 → satu unit baru "Diklat".
	errs, err := svc.SaveDepartmentMap(ctx, admin, map[int64]integration.DepartmentChoice{
		9: {UnitID: igd}, 18: {NewUnit: " Rawat   Jalan "}, 19: {NewUnit: "Diklat"}, 21: {NewUnit: "diklat"},
	})
	if err != nil || len(errs) != 0 {
		t.Fatalf("simpan pemetaan: %v %v", errs, err)
	}
	if testutil.Count(t, f.db, `SELECT COUNT(*) FROM departments WHERE name IN ('Rawat Jalan', 'Diklat') AND code LIKE 'UNT-%'`) != 2 ||
		testutil.Count(t, f.db, `SELECT COUNT(DISTINCT department_id) FROM simrs_department_units WHERE simrs_department_id IN (19, 21)`) != 1 {
		t.Fatal("unit baru dibuat sekali dengan kode otomatis; dua departemen boleh ke unit yang sama")
	}
	if errs, _ := svc.SaveDepartmentMap(ctx, admin, map[int64]integration.DepartmentChoice{9: {UnitID: 99999}}); errs[9] == "" {
		t.Fatal("unit yang tidak ada ditolak")
	}

	l := sync()
	// 361 ditautkan ke ruangan lokal, 362/210/200 ditambah, DIKLAT vs Diklat bentrok nama di unit yang sama.
	if l.Inserted != 4 || l.Updated != 1 || l.Failed != 1 {
		t.Fatalf("hasil sinkron: ditambah %d, diperbarui %d, galat %d", l.Inserted, l.Updated, l.Failed)
	}
	var code, loc, source string
	if err := f.db.QueryRow(`SELECT code, COALESCE(location_note, ''), source FROM rooms WHERE id = ?`, localIGD).Scan(&code, &loc, &source); err != nil {
		t.Fatal(err)
	}
	if code != "SIMRS-361" || loc != "Lantai 1" || source != "SIMRS" {
		t.Fatalf("ruangan lokal ditautkan; gedung/lantai tetap: %s %q %s", code, loc, source)
	}
	if testutil.Count(t, f.db, `SELECT COUNT(*) FROM rooms r JOIN departments d ON d.id = r.department_id WHERE d.name = 'Rawat Jalan' AND r.source = 'SIMRS'`) != 2 {
		t.Fatal("ruangan dept 18 masuk unit Rawat Jalan")
	}

	// Gedung/lantai diatur di SIKAT dan tidak tertimpa sinkron berikutnya.
	if _, err := f.db.Exec(`UPDATE rooms SET location_note = 'Gedung B', local_modified_at = ? WHERE code = 'SIMRS-210'`, f.clk.Now()); err != nil {
		t.Fatal(err)
	}
	f.clk.Advance(61 * 60 * 1e9)
	if l := sync(); l.Inserted != 0 || l.Updated != 0 || l.Conflicts != 0 {
		t.Fatalf("sinkron tanpa perubahan: %+v", l)
	}
	if testutil.Count(t, f.db, `SELECT COUNT(*) FROM rooms WHERE code = 'SIMRS-210' AND location_note = 'Gedung B'`) != 1 {
		t.Fatal("gedung/lantai tetap")
	}

	// Nama berubah di SIMRS → ikut berubah; ruangan hilang dari SIMRS → dinonaktifkan.
	src.rooms = []simrs.Ruang{{ID: 361, Nama: "IGD", DepartemenID: 9}, {ID: 362, Nama: "VK IGD", DepartemenID: 9}, {ID: 210, Nama: "POLI KULIT & KELAMIN", DepartemenID: 18}}
	l = sync()
	if l.Updated != 2 || l.Deactivated < 2 {
		t.Fatalf("perubahan dari SIMRS: diperbarui %d, nonaktif %d", l.Updated, l.Deactivated)
	}
	if testutil.Count(t, f.db, `SELECT COUNT(*) FROM rooms WHERE code = 'SIMRS-200' AND is_active = FALSE`) != 1 ||
		testutil.Count(t, f.db, `SELECT COUNT(*) FROM rooms WHERE code = 'SIMRS-210' AND name = 'POLI KULIT & KELAMIN' AND location_note = 'Gedung B'`) != 1 {
		t.Fatal("ruangan hilang dinonaktifkan; nama diperbarui tanpa menghapus gedung/lantai")
	}

	// Melepas pemetaan dept 18 → ruangannya dinonaktifkan, tidak dihapus.
	if _, err := svc.SaveDepartmentMap(ctx, admin, map[int64]integration.DepartmentChoice{18: {}}); err != nil {
		t.Fatal(err)
	}
	sync()
	if testutil.Count(t, f.db, `SELECT COUNT(*) FROM rooms WHERE code = 'SIMRS-210' AND is_active = FALSE`) != 1 {
		t.Fatal("ruangan departemen yang dilepas dinonaktifkan")
	}
	if testutil.Count(t, f.db, `SELECT COUNT(*) FROM audit_logs WHERE action = 'integration.simrs_department_map'`) < 2 {
		t.Fatal("pemetaan tercatat di jejak audit")
	}
}
