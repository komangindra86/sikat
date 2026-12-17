package activities_test

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
	"testing"
	"time"

	"sikat/internal/activities"
	"sikat/internal/attachments"
	"sikat/internal/clock"
	"sikat/internal/rbac"
	"sikat/internal/testutil"
)

func getAll(m map[string][]string) func(string) []string {
	return func(k string) []string { return m[k] }
}

type fx struct {
	svc                *activities.Service
	tech, other, coord *rbac.User
	head               *rbac.User
	typeID, itID       string
	db                 *sql.DB
}

func setup(t *testing.T) (fx, func(q string, args ...any) int) {
	db := testutil.DB(t)
	clk := clock.NewFake(time.Date(2026, 11, 11, 6, 0, 0, 0, time.UTC)) // 14:00 WITA
	f := fx{svc: activities.NewService(db, clk, attachments.Store{Dir: t.TempDir()})}
	f.tech = &rbac.User{ID: testutil.CreateUser(t, db, "tek1", "TECHNICIAN", "password-tek1", false), RoleCode: rbac.RoleTechnician}
	f.other = &rbac.User{ID: testutil.CreateUser(t, db, "tek2", "TECHNICIAN", "password-tek2", false), RoleCode: rbac.RoleTechnician}
	f.coord = &rbac.User{ID: testutil.CreateUser(t, db, "koor", "COORDINATOR", "password-koor", false), RoleCode: rbac.RoleCoordinator}
	f.head = &rbac.User{ID: testutil.CreateUser(t, db, "kepala", "HEAD", "password-kepala", false), RoleCode: rbac.RoleHead}
	f.db = db
	var tid, it int64
	_ = db.QueryRow(`SELECT id, it_category_id FROM activity_types WHERE name = 'Pengecekan server'`).Scan(&tid, &it)
	f.typeID, f.itID = strconv.FormatInt(tid, 10), strconv.FormatInt(it, 10)
	return f, func(q string, args ...any) int { return testutil.Count(t, db, q, args...) }
}

func (f fx) form(mod map[string]string) map[string]string {
	m := map[string]string{
		"activity_type_id": f.typeID, "it_category_id": f.itID, "title": "Cek server DB", "status": "DONE",
		"result": "Normal", "started_at": "2026-11-11T08:00", "ended_at": "2026-11-11T09:35",
	}
	for k, v := range mod {
		m[k] = v
	}
	return m
}

func TestCreateActivity(t *testing.T) {
	f, count := setup(t)
	ctx := context.Background()
	id, _, errs, err := f.svc.Create(ctx, f.tech, testutil.Form(f.form(nil)),
		getAll(map[string][]string{"support_ids": {strconv.FormatInt(f.other.ID, 10), strconv.FormatInt(f.tech.ID, 10)}}))
	if err != nil || id == 0 {
		t.Fatalf("%v %v", errs, err)
	}
	a, err := f.svc.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if a.No != "KEG-2026-000001" || a.DurationMinutes.Int64 != 95 || a.DurationText() != "1 j 35 mnt" {
		t.Fatalf("nomor/durasi otomatis salah: %s %d %s", a.No, a.DurationMinutes.Int64, a.DurationText())
	}
	if a.Date.Format("2006-01-02") != "2026-11-11" {
		t.Fatalf("tanggal otomatis dari waktu mulai: %s", a.Date)
	}
	if !a.LeadID.Valid || a.LeadID.Int64 != f.tech.ID || len(a.Supports()) != 1 {
		t.Fatalf("pelaksana = pembuat, pelaksana tidak dobel jadi pendukung: %+v", a.Members)
	}
	if count(`SELECT COUNT(*) FROM audit_logs WHERE action = 'activity.create'`) != 1 {
		t.Fatal("pembuatan kegiatan harus tercatat di audit")
	}
	// Petugas tidak bisa menunjuk orang lain sebagai pelaksana utama.
	id2, _, _, _ := f.svc.Create(ctx, f.tech, testutil.Form(f.form(map[string]string{"lead_id": strconv.FormatInt(f.other.ID, 10)})), getAll(nil))
	a2, _ := f.svc.Get(ctx, id2)
	if a2.LeadID.Int64 != f.tech.ID || a2.No != "KEG-2026-000002" {
		t.Fatalf("petugas selalu menjadi pelaksana kegiatannya: %+v", a2)
	}
}

func TestActivityValidation(t *testing.T) {
	f, count := setup(t)
	ctx := context.Background()
	cases := map[string]struct {
		mod   map[string]string
		field string
	}{
		"selesai sebelum mulai":       {map[string]string{"ended_at": "2026-11-11T07:00"}, "ended_at"},
		"selesai tanpa hasil":         {map[string]string{"result": ""}, "result"},
		"selesai di masa depan":       {map[string]string{"ended_at": "2026-11-12T09:00"}, "ended_at"},
		"judul wajib":                 {map[string]string{"title": ""}, "title"},
		"jenis tidak ada":             {map[string]string{"activity_type_id": "9999"}, "activity_type_id"},
		"tiket terkait tidak ada":     {map[string]string{"related_ticket_no": "TKT-2026-999999"}, "related_ticket_no"},
		"rencana tidak punya selesai": {map[string]string{"status": "PLANNED", "result": ""}, "ended_at"},
	}
	for name, c := range cases {
		id, _, errs, err := f.svc.Create(ctx, f.tech, testutil.Form(f.form(c.mod)), getAll(nil))
		if err != nil || id != 0 || errs[c.field] == "" {
			t.Errorf("%s: harus error di %s, dapat id=%d %v %v", name, c.field, id, errs, err)
		}
	}
	if count(`SELECT COUNT(*) FROM internal_activities`) != 0 {
		t.Fatal("kegiatan tidak valid tidak boleh tersimpan")
	}
	// Kegiatan terencana di masa depan boleh.
	id, _, errs, _ := f.svc.Create(ctx, f.tech, testutil.Form(f.form(map[string]string{
		"status": "PLANNED", "result": "", "activity_date": "2026-11-20", "started_at": "", "ended_at": "",
	})), getAll(nil))
	if id == 0 {
		t.Fatalf("rencana kegiatan masa depan harus boleh: %v", errs)
	}
}

func TestActivityAccess(t *testing.T) {
	f, _ := setup(t)
	ctx := context.Background()
	id, _, _, _ := f.svc.Create(ctx, f.tech, testutil.Form(f.form(nil)), getAll(nil))
	a, _ := f.svc.Get(ctx, id)
	if !activities.CanView(a, f.tech) || !activities.CanView(a, f.head) || activities.CanView(a, f.other) || activities.CanView(a, f.coord) {
		t.Fatal("hak lihat: pembuat & Kepala Instalasi boleh; petugas lain dan koordinator tidak")
	}
	for _, u := range []*rbac.User{f.other, f.coord} {
		if _, _, err := f.svc.Update(ctx, u, id, testutil.Form(f.form(nil)), getAll(nil)); err != activities.ErrForbidden {
			t.Fatalf("%s tidak boleh mengubah kegiatan orang lain, dapat %v", u.RoleCode, err)
		}
	}
	// Kepala Instalasi boleh mengubah dan mengganti pelaksana.
	_, errs, err := f.svc.Update(ctx, f.head, id, testutil.Form(f.form(map[string]string{
		"lead_id": strconv.FormatInt(f.other.ID, 10), "result": "Disk 62%",
	})), getAll(nil))
	if err != nil || errs != nil {
		t.Fatalf("%v %v", errs, err)
	}
	a, _ = f.svc.Get(ctx, id)
	if a.LeadID.Int64 != f.other.ID || a.Result.String != "Disk 62%" {
		t.Fatalf("perubahan Kepala Instalasi: %+v", a)
	}

	mine, total, _ := f.svc.List(ctx, activities.Filter{MemberID: f.other.ID})
	if total != 1 || mine[0].ID != id {
		t.Fatalf("filter anggota: %d", total)
	}
	_, total, _ = f.svc.List(ctx, activities.Filter{From: time.Date(2026, 12, 1, 0, 0, 0, 0, clock.Location)})
	if total != 0 {
		t.Fatal("filter tanggal harus mengecualikan kegiatan November")
	}
	if n, _ := f.svc.MonthCount(ctx, f.other.ID); n != 1 {
		t.Fatalf("jumlah kegiatan selesai bulan ini: %d", n)
	}
}

func TestDeleteActivityOnlyByCreator(t *testing.T) {
	f, count := setup(t)
	ctx := context.Background()
	id, _, errs, err := f.svc.Create(ctx, f.tech, testutil.Form(f.form(nil)),
		getAll(map[string][]string{"support_ids": {strconv.FormatInt(f.other.ID, 10)}}))
	if err != nil || id == 0 {
		t.Fatalf("%v %v", errs, err)
	}
	pdf, err := attachments.Process(strings.NewReader("%PDF-1.4\n%%EOF\n"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.AddPhotos(ctx, f.tech, id, []activities.Upload{{Processed: pdf, Name: "bukti.pdf"}}); err != nil {
		t.Fatal(err)
	}
	a, _ := f.svc.Get(ctx, id)
	if !activities.CanDelete(a, f.tech) || !activities.CanDelete(a, f.head) || activities.CanDelete(a, f.other) || activities.CanDelete(a, f.coord) {
		t.Fatal("yang boleh menghapus: pembuat dan Kepala Instalasi (bukan pendukung, bukan koordinator)")
	}
	for _, u := range []*rbac.User{f.other, f.coord} {
		if err := f.svc.Delete(ctx, u, id); err != activities.ErrForbidden {
			t.Fatalf("%s tidak boleh menghapus, dapat %v", u.RoleCode, err)
		}
	}
	var key string
	if err := f.db.QueryRow(`SELECT storage_key FROM attachments WHERE activity_id = ?`, id).Scan(&key); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Delete(ctx, f.tech, id); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Get(ctx, id); err != activities.ErrNotFound {
		t.Fatalf("kegiatan harus terhapus, dapat %v", err)
	}
	if count(`SELECT COUNT(*) FROM activity_members WHERE activity_id = ?`, id) != 0 || count(`SELECT COUNT(*) FROM attachments WHERE activity_id = ?`, id) != 0 {
		t.Fatal("anggota & lampiran ikut terhapus")
	}
	if count(`SELECT COUNT(*) FROM audit_logs WHERE action = 'activity.delete' AND entity_id = ?`, id) != 1 {
		t.Fatal("penghapusan tercatat di audit")
	}
	if _, err := f.svc.Store().Open(key); err == nil {
		t.Fatal("file lampiran ikut dihapus")
	}
}

func TestHeadDeletesAnyActivity(t *testing.T) {
	f, count := setup(t)
	ctx := context.Background()
	id, _, errs, err := f.svc.Create(ctx, f.tech, testutil.Form(f.form(nil)), getAll(nil))
	if err != nil || id == 0 {
		t.Fatalf("%v %v", errs, err)
	}
	if err := f.svc.Delete(ctx, f.head, id); err != nil {
		t.Fatalf("Kepala Instalasi boleh menghapus kegiatan petugas: %v", err)
	}
	if count(`SELECT COUNT(*) FROM internal_activities WHERE id = ?`, id) != 0 {
		t.Fatal("kegiatan terhapus")
	}
	if count(`SELECT COUNT(*) FROM audit_logs WHERE action = 'activity.delete' AND entity_id = ? AND actor_user_id = ?`, id, f.head.ID) != 1 {
		t.Fatal("penghapusan oleh Kepala tercatat di audit atas namanya")
	}
}
