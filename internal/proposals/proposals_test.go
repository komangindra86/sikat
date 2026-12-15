package proposals_test

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"strings"
	"testing"
	"time"

	"sikat/internal/attachments"
	"sikat/internal/clock"
	"sikat/internal/proposals"
	"sikat/internal/rbac"
	"sikat/internal/testutil"
)

// fileHeader membuat *multipart.FileHeader seperti hasil unggahan form.
func fileHeader(t *testing.T, name string, data []byte) *multipart.FileHeader {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("document", name)
	_, _ = fw.Write(data)
	_ = mw.Close()
	form, err := multipart.NewReader(&buf, mw.Boundary()).ReadForm(32 << 20)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = form.RemoveAll() })
	return form.File["document"][0]
}

func TestReadFile(t *testing.T) {
	pdf := []byte("%PDF-1.7\n isi kajian")
	f, msg, err := proposals.ReadFile(fileHeader(t, `C:\Dokumen\Kajian Printer.PDF`, pdf))
	if err != nil || msg != "" || f.Ext != "pdf" || f.Mime != "application/pdf" || f.Name != "Kajian Printer.PDF" {
		t.Fatalf("PDF valid: %+v %q %v", f, msg, err)
	}
	if f, msg, _ := proposals.ReadFile(fileHeader(t, "kajian.docx", []byte("PK\x03\x04 zip"))); msg != "" || !strings.Contains(f.Mime, "wordprocessingml") {
		t.Fatalf("docx valid: %q", msg)
	}
	for name, data := range map[string][]byte{
		"kajian.exe":  []byte("MZ\x90\x00"),      // jenis tidak diterima
		"kajian.pdf":  []byte("<html>bukan pdf"), // isi tidak sesuai ekstensi
		"kajian.xlsx": []byte("%PDF-1.4"),
		"kajian.doc":  {},
	} {
		if _, msg, err := proposals.ReadFile(fileHeader(t, name, data)); err != nil || msg == "" {
			t.Errorf("%s harus ditolak: %q %v", name, msg, err)
		}
	}
	if _, msg, _ := proposals.ReadFile(nil); msg == "" {
		t.Error("dokumen wajib dilampirkan")
	}
	big := append([]byte("%PDF-"), make([]byte, proposals.MaxFileBytes)...)
	if _, msg, _ := proposals.ReadFile(fileHeader(t, "besar.pdf", big)); !strings.Contains(msg, "10 MB") {
		t.Errorf("dokumen > 10 MB ditolak: %q", msg)
	}
}

func TestParseDraftAndSize(t *testing.T) {
	_, _, errs := proposals.ParseDraft(testutil.Form(map[string]string{"kind": "LAIN", "title": strings.Repeat("x", 201),
		"requester_name": strings.Repeat("x", 121)}))
	for _, f := range []string{"kind", "title", "summary", "requester_name"} {
		if errs[f] == "" {
			t.Errorf("field %s harus error: %v", f, errs)
		}
	}
	// Unit & pengusul opsional; tiket asal dari field tersembunyi.
	d, _, errs := proposals.ParseDraft(testutil.Form(map[string]string{"kind": "SYSTEM", "title": " Aplikasi antrean ", "summary": "x",
		"ticket_id": "7"}))
	if len(errs) != 0 || d.Title != "Aplikasi antrean" || d.DepartmentID != 0 || d.TicketID != 7 {
		t.Fatalf("draft valid: %+v %v", d, errs)
	}
	for n, want := range map[int64]string{1: "1 KB", 850 * 1024: "850 KB", 2516582: "2,4 MB"} {
		if got := proposals.SizeText(n); got != want {
			t.Errorf("SizeText(%d) = %q, ingin %q", n, got, want)
		}
	}
}

func TestCreateArchivesWithCreator(t *testing.T) {
	db := testutil.DB(t)
	ctx := context.Background()
	clk := clock.NewFake(time.Date(2026, 12, 3, 2, 0, 0, 0, time.UTC))
	headID := testutil.CreateUser(t, db, "kepala", rbac.RoleHead, "password-kepala-123", false)
	now := clk.Now()
	res, err := db.Exec(`INSERT INTO departments (code, name, created_at, updated_at) VALUES ('FAR', 'Farmasi', ?, ?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	dept, _ := res.LastInsertId()
	store := attachments.Store{Dir: t.TempDir()}
	svc := proposals.NewService(db, clk, store)
	head := &rbac.User{ID: headID, RoleCode: rbac.RoleHead}

	pdf := []byte("%PDF-1.7 kajian printer label")
	f, _, _ := proposals.ReadFile(fileHeader(t, "kajian.pdf", pdf))
	if _, errs, err := svc.Create(ctx, head, proposals.Draft{Kind: "DEVICE", Title: "x", Summary: "x", DepartmentID: 999, TicketID: 999}, f); err != nil ||
		errs["department_id"] == "" || errs["ticket_id"] == "" {
		t.Fatalf("unit & tiket tidak dikenal ditolak: %v %v", errs, err)
	}
	id, errs, err := svc.Create(ctx, head, proposals.Draft{Kind: "DEVICE", Title: "Printer label Farmasi", Summary: "2 unit printer label",
		DepartmentID: dept, RequesterName: "Sari", Items: []proposals.ItemDraft{{Name: "Printer label", Qty: 2, Unit: "unit"}}}, f)
	if err != nil || len(errs) > 0 {
		t.Fatalf("simpan kajian: %v %v", errs, err)
	}
	p, err := svc.Get(ctx, id)
	if err != nil || p.No() != "KJN-00001" || p.DepartmentName.String != "Farmasi" || p.RequesterName.String != "Sari" ||
		p.CreatedByName.String != "User kepala" || p.TicketID.Valid {
		t.Fatalf("kajian tersimpan: %+v %v", p, err)
	}
	if fh, err := store.Open(p.FileKey); err != nil {
		t.Fatal(err)
	} else {
		got, _ := io.ReadAll(fh)
		fh.Close()
		if !bytes.Equal(got, pdf) || !strings.HasSuffix(p.FileKey, ".pdf") {
			t.Fatal("dokumen tersimpan utuh dengan ekstensi aslinya")
		}
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM audit_logs WHERE action = 'proposal.create' AND entity_id = ? AND actor_user_id = ?`, id, headID); n != 1 {
		t.Fatal("input kajian tercatat di jejak audit")
	}
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM outbox_events`); n != 0 {
		t.Fatal("input kajian oleh Kepala tidak memicu notifikasi")
	}
	if _, err := svc.Get(ctx, 999); err != proposals.ErrNotFound {
		t.Fatal("kajian tidak ada")
	}
}

func TestParseItems(t *testing.T) {
	items, rows, msg := proposals.ParseItems([]string{" Printer label ", "", "Tablet"}, []string{"2", "1", "1"}, []string{"", "", "buah"})
	if msg != "" || len(items) != 2 || items[0] != (proposals.ItemDraft{Name: "Printer label", Qty: 2, Unit: "unit"}) || items[1].Unit != "buah" ||
		len(rows) != proposals.ItemRows {
		t.Fatalf("baris kosong dilewati, satuan bawaan unit: %+v %d %q", items, len(rows), msg)
	}
	for _, c := range []struct{ names, qtys []string }{
		{[]string{"Printer"}, []string{"0"}}, {[]string{"Printer"}, []string{"dua"}}, {[]string{""}, []string{"3"}},
	} {
		if _, _, msg := proposals.ParseItems(c.names, c.qtys, nil); msg == "" {
			t.Errorf("harus ditolak: %v %v", c.names, c.qtys)
		}
	}
	for want, c := range map[string][3]int{"PLANNED": {3, 0, 0}, "PARTIAL": {3, 2, 2}, "DELIVERED": {3, 3, 1}, "DONE": {3, 3, 3}} {
		if got := proposals.Realization(c[0], c[1], c[2]); got != want {
			t.Errorf("Realization%v = %s, ingin %s", c, got, want)
		}
	}
	if proposals.Realization(0, 0, 0) != proposals.RealPlanned {
		t.Error("tanpa rincian: belum terealisasi")
	}
}

// Contoh: minta 2 printer dan 1 tablet. Status berjalan dari belum terealisasi sampai selesai.
func TestRealizationFlow(t *testing.T) {
	db := testutil.DB(t)
	ctx := context.Background()
	clk := clock.NewFake(time.Date(2026, 12, 3, 2, 0, 0, 0, time.UTC))
	headID := testutil.CreateUser(t, db, "kepala", rbac.RoleHead, "password-kepala-123", false)
	svc := proposals.NewService(db, clk, attachments.Store{Dir: t.TempDir()})
	head := &rbac.User{ID: headID, RoleCode: rbac.RoleHead}
	f, _, _ := proposals.ReadFile(fileHeader(t, "kajian.pdf", []byte("%PDF-1.7")))
	if _, errs, _ := svc.Create(ctx, head, proposals.Draft{Kind: "DEVICE", Title: "x", Summary: "x"}, f); errs["items"] == "" {
		t.Fatal("kajian wajib punya rincian barang")
	}
	id, errs, err := svc.Create(ctx, head, proposals.Draft{Kind: "DEVICE", Title: "Printer & tablet", Summary: "x",
		Items: []proposals.ItemDraft{{Name: "Printer", Qty: 2, Unit: "unit"}, {Name: "Tablet", Qty: 1, Unit: "unit"}}}, f)
	if err != nil || len(errs) > 0 {
		t.Fatalf("simpan: %v %v", errs, err)
	}
	items, _ := svc.Items(ctx, id)
	printer, tablet := items[0].ID, items[1].ID
	today := clk.Now()
	status := func(want string, qty, rcv, dist int) {
		t.Helper()
		p, err := svc.Get(ctx, id)
		if err != nil || p.Realization != want || p.ItemsQty != qty || p.ItemsReceived != rcv || p.ItemsDelivered != dist {
			t.Fatalf("status %s %d/%d/%d, dapat %s %d/%d/%d %v", want, qty, rcv, dist, p.Realization, p.ItemsQty, p.ItemsReceived, p.ItemsDelivered, err)
		}
	}
	record := func(item int64, kind string, qty int, note string) string {
		t.Helper()
		msg, err := svc.Record(ctx, head, id, proposals.LogDraft{ItemID: item, Kind: kind, Qty: qty, On: today, Note: note})
		if err != nil {
			t.Fatal(err)
		}
		return msg
	}
	status("PLANNED", 3, 0, 0)
	if msg := record(printer, proposals.LogDistributed, 1, "Farmasi"); msg == "" {
		t.Fatal("belum datang: tidak bisa diserahkan")
	}
	if msg := record(printer, proposals.LogReceived, 1, "BAST 12"); msg != "" {
		t.Fatal(msg)
	}
	status("PARTIAL", 3, 1, 0)
	if msg := record(printer, proposals.LogReceived, 2, ""); msg == "" {
		t.Fatal("datang melebihi yang diminta ditolak")
	}
	record(printer, proposals.LogReceived, 1, "")
	record(tablet, proposals.LogReceived, 1, "")
	status("DELIVERED", 3, 3, 0)
	record(printer, proposals.LogDistributed, 2, "Farmasi, diterima Sari")
	if msg := record(printer, proposals.LogDistributed, 1, "Farmasi"); msg == "" {
		t.Fatal("diserahkan melebihi yang datang ditolak")
	}
	status("DELIVERED", 3, 3, 2)
	record(tablet, proposals.LogDistributed, 1, "Poli Anak")
	status("DONE", 3, 3, 3)

	logs, _ := svc.Logs(ctx, id)
	if len(logs) != 5 {
		t.Fatalf("riwayat realisasi: %d", len(logs))
	}
	var tabletIn, tabletOut int64
	for _, l := range logs {
		if l.ItemName == "Tablet" && l.Kind == proposals.LogReceived {
			tabletIn = l.ID
		}
		if l.ItemName == "Tablet" && l.Kind == proposals.LogDistributed {
			tabletOut = l.ID
		}
	}
	if msg, _ := svc.CancelLog(ctx, head, id, tabletIn); msg == "" {
		t.Fatal("barang datang yang sudah diserahkan tidak bisa dibatalkan lebih dulu")
	}
	if msg, err := svc.CancelLog(ctx, head, id, tabletOut); msg != "" || err != nil {
		t.Fatal(msg, err)
	}
	status("DELIVERED", 3, 3, 2)
	if msg, _ := svc.DeleteItem(ctx, head, id, tablet); msg == "" {
		t.Fatal("barang yang punya catatan tidak bisa dihapus")
	}
	if msg, _ := svc.AddItem(ctx, head, id, proposals.ItemRow{Name: "Scanner", Qty: "1"}); msg != "" {
		t.Fatal(msg)
	}
	status("PARTIAL", 4, 3, 2)
	items, _ = svc.Items(ctx, id)
	if msg, err := svc.DeleteItem(ctx, head, id, items[2].ID); msg != "" || err != nil {
		t.Fatal(msg, err)
	}
	status("DELIVERED", 3, 3, 2)
	if n := testutil.Count(t, db, `SELECT COUNT(*) FROM audit_logs WHERE entity_type = 'proposals' AND entity_id = ? AND action LIKE 'proposal.%'`, id); n != 9 {
		t.Errorf("setiap perubahan realisasi tercatat di audit: %d", n)
	}
	if _, errs := proposals.ParseLog(testutil.Form(map[string]string{"item_id": "1", "kind": "DISTRIBUTED", "qty": "1", "happened_on": "2026-12-03"}), today); len(errs) != 1 || errs["note"] == "" {
		t.Error("penyerahan wajib mencantumkan penerima")
	}
	if _, errs := proposals.ParseLog(testutil.Form(map[string]string{"item_id": "1", "kind": "RECEIVED", "qty": "1", "happened_on": "2026-12-04"}), today); errs["happened_on"] == "" {
		t.Error("tanggal di masa depan ditolak")
	}
}

func TestCleanLink(t *testing.T) {
	ok := map[string]string{
		"":                                    "",
		"  https://e-katalog.lkpp.go.id/p/1 ": "https://e-katalog.lkpp.go.id/p/1",
		"http://intranet.rs/kajian":           "http://intranet.rs/kajian",
		"drive.google.com/file/d/abc":         "https://drive.google.com/file/d/abc",
	}
	for in, want := range ok {
		if got, msg := proposals.CleanLink(in); got != want || msg != "" {
			t.Errorf("CleanLink(%q) = %q %q, mau %q", in, got, msg, want)
		}
	}
	for _, in := range []string{"javascript:alert(1)", "ftp://x.test/a", "https://", "https://a b.test", "https://x.test/" + strings.Repeat("a", 500)} {
		if _, msg := proposals.CleanLink(in); msg == "" {
			t.Errorf("CleanLink(%q) harus ditolak", in)
		}
	}
}
