package tickets_test

import (
	"context"
	"strings"
	"testing"

	"sikat/internal/rbac"
	"sikat/internal/testutil"
	"sikat/internal/tickets"
)

func TestCorrectLocation(t *testing.T) {
	w := setupWF(t)
	ctx := context.Background()
	c, _ := w.newClaimed(t) // pelapor memilih Keuangan · Kasir (tidak kritis)

	// Petugas lain (bukan tim tiket) tidak boleh.
	if _, err := w.svc.CorrectLocation(ctx, c.ID, w.other, w.critDept, w.critRoom, "salah unit"); err != tickets.ErrForbidden {
		t.Fatalf("petugas di luar tim tiket ditolak, dapat %v", err)
	}
	// Validasi: alasan wajib, ruangan harus milik unit yang dipilih, lokasi harus berubah.
	cases := map[string]struct {
		dept, room int64
		reason     string
		field      string
	}{
		"alasan wajib":         {w.critDept, w.critRoom, "", "location_reason"},
		"unit wajib":           {0, 0, "salah", "location_department_id"},
		"ruangan unit lain":    {w.critDept, w.room, "salah", "location_room_id"},
		"lokasi tidak berubah": {w.dept, w.room, "salah", "location_department_id"},
	}
	for name, cs := range cases {
		errs, err := w.svc.CorrectLocation(ctx, c.ID, w.tech, cs.dept, cs.room, cs.reason)
		if err != nil || errs[cs.field] == "" {
			t.Errorf("%s: harus error di %s, dapat %v %v", name, cs.field, errs, err)
		}
	}

	// Penanggung jawab mengoreksi ke ICU · Nurse station: unit, ruangan, layanan kritis ikut berubah.
	if errs, err := w.svc.CorrectLocation(ctx, c.ID, w.tech, w.critDept, w.critRoom, "gangguan di ICU, bukan kasir"); err != nil || errs != nil {
		t.Fatalf("%v %v", errs, err)
	}
	tk, hist, _, err := w.svc.Get(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if tk.DepartmentID.Int64 != w.critDept || tk.RoomID.Int64 != w.critRoom || !tk.CriticalService {
		t.Fatalf("lokasi baru tersimpan: %+v %+v %v", tk.DepartmentID, tk.RoomID, tk.CriticalService)
	}
	last := hist[0] // histori terbaru lebih dulu
	if last.EventType != tickets.EventLocationChanged || !strings.Contains(last.Note.String, "Keuangan · Kasir → ICU · Nurse station") {
		t.Fatalf("histori koreksi lokasi: %s %q", last.EventType, last.Note.String)
	}

	// Unit saja (tanpa ruangan) boleh.
	if errs, err := w.svc.CorrectLocation(ctx, c.ID, w.tech, w.dept, 0, "ruangan tidak diketahui"); err != nil || errs != nil {
		t.Fatalf("%v %v", errs, err)
	}
	tk, _, _, _ = w.svc.Get(ctx, c.ID)
	if tk.DepartmentID.Int64 != w.dept || tk.RoomID.Valid || tk.CriticalService {
		t.Fatalf("unit tanpa ruangan: %+v %+v %v", tk.DepartmentID, tk.RoomID, tk.CriticalService)
	}

	// Anggota pendukung boleh; koordinator & Kepala Instalasi boleh walau bukan tim tiket.
	if err := w.svc.AddSupport(ctx, c.ID, w.tech, w.other.ID); err != nil {
		t.Fatal(err)
	}
	if errs, err := w.svc.CorrectLocation(ctx, c.ID, w.other, w.dept, w.otherRoom, "di ruang admin"); err != nil || errs != nil {
		t.Fatalf("pendukung: %v %v", errs, err)
	}
	head := user(testutil.CreateUser(t, w.db, "kepala", "HEAD", "password-kepala", false), rbac.RoleHead)
	for _, u := range []*rbac.User{w.coord, head} {
		room := w.room
		if u == head {
			room = w.otherRoom
		}
		if errs, err := w.svc.CorrectLocation(ctx, c.ID, u, w.dept, room, "koreksi"); err != nil || errs != nil {
			t.Fatalf("%s: %v %v", u.RoleCode, errs, err)
		}
	}
	if n := testutil.Count(t, w.db, `SELECT COUNT(*) FROM ticket_histories WHERE ticket_id = ? AND event_type = 'LOCATION_CHANGED'`, c.ID); n != 5 {
		t.Fatalf("setiap koreksi tercatat di histori: %d", n)
	}

	// Tiket dibatalkan tidak bisa dikoreksi.
	if _, err := w.svc.Cancel(ctx, c.ID, w.coord, "duplikat"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.CorrectLocation(ctx, c.ID, w.coord, w.critDept, w.critRoom, "x"); err != tickets.ErrTransition {
		t.Fatalf("tiket dibatalkan ditolak, dapat %v", err)
	}
}

func TestMyTicketsIncludeFinished(t *testing.T) {
	w := setupWF(t)
	ctx := context.Background()
	done, _ := w.newClaimed(t)
	if err := w.svc.Start(ctx, done.ID, w.tech); err != nil {
		t.Fatal(err)
	}
	if errs, err := w.svc.Resolve(ctx, done.ID, w.tech, tickets.ResolveInput{Action: "Ganti PSU", Result: "FIXED"}); err != nil || errs != nil {
		t.Fatalf("%v %v", errs, err)
	}
	w.clk.Advance(1)
	active, _ := w.newClaimed(t)

	all, total, err := w.svc.Queue(ctx, tickets.QueueFilter{Mode: "mine", UserID: w.tech.ID, Limit: 10})
	if err != nil || total != 2 || all[0].ID != active.ID || all[1].ID != done.ID {
		t.Fatalf("tiket saya memuat yang aktif (di atas) dan yang selesai: %d %v", total, err)
	}
	for stage, want := range map[string]int64{tickets.StageActive: active.ID, tickets.StageDone: done.ID} {
		list, n, err := w.svc.Queue(ctx, tickets.QueueFilter{Mode: "mine", Stage: stage, UserID: w.tech.ID, Limit: 10})
		if err != nil || n != 1 || list[0].ID != want {
			t.Fatalf("tahap %s: %d %v", stage, n, err)
		}
	}
	m, err := w.svc.MineCounts(ctx, w.tech.ID)
	if err != nil || m.Active != 1 || m.Done != 1 || m.All() != 2 {
		t.Fatalf("jumlah per tahap: %+v %v", m, err)
	}
	if _, n, _ := w.svc.Queue(ctx, tickets.QueueFilter{Mode: "mine", UserID: w.other.ID, Limit: 10}); n != 0 {
		t.Fatal("tiket saya hanya tiket yang diambil pengguna itu")
	}
}
