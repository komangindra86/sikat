package proposals

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"sikat/internal/audit"
	"sikat/internal/clock"
	"sikat/internal/rbac"
)

// Status realisasi kajian, dihitung dari jumlah barang yang diminta, datang, dan diserahkan.
const (
	RealPlanned   = "PLANNED"   // belum ada barang yang datang
	RealPartial   = "PARTIAL"   // sebagian barang sudah datang
	RealDelivered = "DELIVERED" // semua barang datang, belum semuanya diserahkan
	RealDone      = "DONE"      // semua barang sudah diserahkan ke unit/user
)

// Jenis catatan realisasi.
const (
	LogReceived    = "RECEIVED"
	LogDistributed = "DISTRIBUTED"
)

// ItemRows: jumlah baris rincian barang di form input kajian.
const ItemRows = 5

// maxQty: batas jumlah per barang.
const maxQty = 9999

// Realization menghitung status realisasi dari total diminta, datang, dan diserahkan.
func Realization(qty, received, distributed int) string {
	switch {
	case received == 0:
		return RealPlanned
	case received < qty:
		return RealPartial
	case distributed < qty:
		return RealDelivered
	default:
		return RealDone
	}
}

// Item adalah satu barang yang diminta dalam kajian.
type Item struct {
	ID          int64
	Name        string
	Qty         int
	Unit        string
	Received    int
	Distributed int
}

// Waiting adalah jumlah yang belum datang.
func (i Item) Waiting() int { return i.Qty - i.Received }

// Held adalah jumlah yang sudah datang tetapi belum diserahkan.
func (i Item) Held() int { return i.Received - i.Distributed }

// Done: semua barang ini sudah diserahkan.
func (i Item) Done() bool { return i.Distributed >= i.Qty }

// Log adalah satu catatan barang datang atau diserahkan.
type Log struct {
	ID        int64
	ItemName  string
	Unit      string
	Kind      string
	Qty       int
	On        time.Time
	Note      sql.NullString
	ByName    string
	CreatedAt time.Time
}

// ItemDraft adalah isian satu barang.
type ItemDraft struct {
	Name string
	Qty  int
	Unit string
}

// ItemRow adalah isian baris barang untuk diisi ulang di form.
type ItemRow struct{ Name, Qty, Unit string }

// ParseItems membaca baris rincian barang. Baris tanpa nama dilewati. rows selalu
// berisi minimal ItemRows baris untuk diisi ulang.
func ParseItems(names, qtys, units []string) ([]ItemDraft, []ItemRow, string) {
	at := func(s []string, i int) string {
		if i < len(s) {
			return strings.TrimSpace(s[i])
		}
		return ""
	}
	var items []ItemDraft
	var rows []ItemRow
	msg := ""
	for i := 0; i < len(names) || i < len(qtys); i++ {
		row := ItemRow{Name: at(names, i), Qty: at(qtys, i), Unit: at(units, i)}
		rows = append(rows, row)
		if row.Name == "" {
			if msg == "" && row.Qty != "" && row.Qty != "1" {
				msg = fmt.Sprintf("Baris %d: isi nama barang.", i+1)
			}
			continue
		}
		d, m := checkItem(row)
		if m != "" {
			if msg == "" {
				msg = fmt.Sprintf("Baris %d: %s", i+1, m)
			}
			continue
		}
		items = append(items, d)
	}
	for len(rows) < ItemRows {
		rows = append(rows, ItemRow{Qty: "1"})
	}
	return items, rows, msg
}

// checkItem memeriksa satu baris barang.
func checkItem(row ItemRow) (ItemDraft, string) {
	d := ItemDraft{Name: row.Name, Unit: row.Unit}
	if d.Unit == "" {
		d.Unit = "unit"
	}
	if d.Name == "" {
		return d, "isi nama barang."
	}
	if utf8.RuneCountInString(d.Name) > 150 {
		return d, "nama barang maksimal 150 karakter."
	}
	if utf8.RuneCountInString(d.Unit) > 30 {
		return d, "satuan maksimal 30 karakter."
	}
	n, err := strconv.Atoi(row.Qty)
	if err != nil || n < 1 || n > maxQty {
		return d, fmt.Sprintf("jumlah %s harus angka 1–%d.", d.Name, maxQty)
	}
	d.Qty = n
	return d, ""
}

// insertItems menyimpan rincian barang kajian di dalam transaksi.
func insertItems(ctx context.Context, tx *sql.Tx, proposalID int64, items []ItemDraft, now time.Time) error {
	for _, it := range items {
		if _, err := tx.ExecContext(ctx, `INSERT INTO proposal_items (proposal_id, name, qty, unit, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?)`, proposalID, it.Name, it.Qty, it.Unit, now, now); err != nil {
			return err
		}
	}
	return nil
}

// refresh menghitung ulang status realisasi kajian.
func refresh(ctx context.Context, tx *sql.Tx, proposalID int64, now time.Time) (string, error) {
	var q, r, d int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(qty), 0), COALESCE(SUM(received_qty), 0), COALESCE(SUM(distributed_qty), 0)
		FROM proposal_items WHERE proposal_id = ?`, proposalID).Scan(&q, &r, &d); err != nil {
		return "", err
	}
	st := Realization(q, r, d)
	_, err := tx.ExecContext(ctx, `UPDATE proposals SET realization = ?, updated_at = ? WHERE id = ?`, st, now, proposalID)
	return st, err
}

// Items mengembalikan rincian barang kajian.
func (s *Service) Items(ctx context.Context, proposalID int64) ([]Item, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, qty, unit, received_qty, distributed_qty
		FROM proposal_items WHERE proposal_id = ? ORDER BY id`, proposalID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		var i Item
		if err := rows.Scan(&i.ID, &i.Name, &i.Qty, &i.Unit, &i.Received, &i.Distributed); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

// Logs mengembalikan riwayat realisasi kajian (terbaru lebih dulu).
func (s *Service) Logs(ctx context.Context, proposalID int64) ([]Log, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT l.id, i.name, i.unit, l.kind, l.qty, l.happened_on, l.note, u.full_name, l.created_at
		  FROM proposal_item_logs l
		  JOIN proposal_items i ON i.id = l.item_id
		  JOIN users u ON u.id = l.created_by
		 WHERE i.proposal_id = ?
		 ORDER BY l.happened_on DESC, l.id DESC`, proposalID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Log
	for rows.Next() {
		var l Log
		if err := rows.Scan(&l.ID, &l.ItemName, &l.Unit, &l.Kind, &l.Qty, &l.On, &l.Note, &l.ByName, &l.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// AddItem menambah barang ke rincian kajian. Mengembalikan pesan bila isian ditolak.
func (s *Service) AddItem(ctx context.Context, u *rbac.User, proposalID int64, row ItemRow) (string, error) {
	d, msg := checkItem(row)
	if msg != "" {
		return strings.ToUpper(msg[:1]) + msg[1:], nil
	}
	return "", s.inTx(ctx, proposalID, func(tx *sql.Tx, now time.Time) error {
		if err := insertItems(ctx, tx, proposalID, []ItemDraft{d}, now); err != nil {
			return err
		}
		return s.audit(ctx, tx, u, now, proposalID, "proposal.item_add", map[string]any{"name": d.Name, "qty": d.Qty, "unit": d.Unit})
	})
}

// DeleteItem menghapus barang yang belum pernah dicatat datang.
func (s *Service) DeleteItem(ctx context.Context, u *rbac.User, proposalID, itemID int64) (string, error) {
	var msg string
	err := s.inTx(ctx, proposalID, func(tx *sql.Tx, now time.Time) error {
		var name string
		var logs int
		err := tx.QueryRowContext(ctx, `SELECT i.name, (SELECT COUNT(*) FROM proposal_item_logs l WHERE l.item_id = i.id)
			FROM proposal_items i WHERE i.id = ? AND i.proposal_id = ? FOR UPDATE`, itemID, proposalID).Scan(&name, &logs)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if logs > 0 {
			msg = name + " sudah punya catatan realisasi. Batalkan catatannya dulu bila barang ini memang dihapus."
			return nil
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM proposal_items WHERE id = ?`, itemID); err != nil {
			return err
		}
		return s.audit(ctx, tx, u, now, proposalID, "proposal.item_delete", map[string]any{"name": name})
	})
	return msg, err
}

// LogDraft adalah isian catat barang datang/diserahkan.
type LogDraft struct {
	ItemID int64
	Kind   string
	Qty    int
	On     time.Time
	Note   string
}

// ParseLog membaca isian catatan realisasi; errs per field (item_id, kind, qty,
// happened_on, note). now: untuk menolak tanggal di masa depan.
func ParseLog(get func(string) string, now time.Time) (LogDraft, map[string]string) {
	errs := map[string]string{}
	d := LogDraft{Kind: get("kind"), Note: strings.TrimSpace(get("note"))}
	d.ItemID, _ = strconv.ParseInt(get("item_id"), 10, 64)
	if d.ItemID <= 0 {
		errs["item_id"] = "Pilih barang."
	}
	if d.Kind != LogReceived && d.Kind != LogDistributed {
		errs["kind"] = "Pilih Barang datang atau Diserahkan ke user."
	}
	n, err := strconv.Atoi(strings.TrimSpace(get("qty")))
	if err != nil || n < 1 || n > maxQty {
		errs["qty"] = "Jumlah harus angka minimal 1."
	}
	d.Qty = n
	y, m, dd := now.In(clock.Location).Date()
	t, err := time.ParseInLocation("2006-01-02", get("happened_on"), clock.Location)
	switch {
	case err != nil:
		errs["happened_on"] = "Isi tanggal dengan benar."
	case t.After(time.Date(y, m, dd, 0, 0, 0, 0, clock.Location)):
		errs["happened_on"] = "Tanggal tidak boleh di masa depan."
	}
	d.On = t
	switch {
	case d.Kind == LogDistributed && d.Note == "":
		errs["note"] = "Untuk penyerahan, isi unit dan nama penerima barang, mis. Farmasi – Sari."
	case utf8.RuneCountInString(d.Note) > 500:
		errs["note"] = "Keterangan maksimal 500 karakter."
	}
	return d, errs
}

// Record mencatat barang datang atau diserahkan dan menghitung ulang status kajian.
// Mengembalikan pesan bila jumlahnya melebihi sisa.
func (s *Service) Record(ctx context.Context, u *rbac.User, proposalID int64, d LogDraft) (string, error) {
	var msg string
	err := s.inTx(ctx, proposalID, func(tx *sql.Tx, now time.Time) error {
		var it Item
		err := tx.QueryRowContext(ctx, `SELECT id, name, qty, unit, received_qty, distributed_qty FROM proposal_items
			WHERE id = ? AND proposal_id = ? FOR UPDATE`, d.ItemID, proposalID).Scan(&it.ID, &it.Name, &it.Qty, &it.Unit, &it.Received, &it.Distributed)
		if errors.Is(err, sql.ErrNoRows) {
			msg = "Barang tidak ditemukan di kajian ini."
			return nil
		}
		if err != nil {
			return err
		}
		col := "received_qty"
		if d.Kind == LogReceived {
			if d.Qty > it.Waiting() {
				msg = fmt.Sprintf("%s: tinggal %d %s yang belum datang.", it.Name, it.Waiting(), it.Unit)
				if it.Waiting() == 0 {
					msg = it.Name + " sudah datang semua."
				}
				return nil
			}
		} else {
			col = "distributed_qty"
			if d.Qty > it.Held() {
				msg = fmt.Sprintf("%s: hanya %d %s yang sudah datang dan belum diserahkan.", it.Name, it.Held(), it.Unit)
				if it.Held() == 0 {
					msg = it.Name + ": belum ada barang datang yang bisa diserahkan. Catat barang datang dulu."
				}
				return nil
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE proposal_items SET `+col+` = `+col+` + ?, updated_at = ? WHERE id = ?`, d.Qty, now, it.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO proposal_item_logs (item_id, kind, qty, happened_on, note, created_by, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, it.ID, d.Kind, d.Qty, d.On.Format("2006-01-02"), nullStr(d.Note), u.ID, now); err != nil {
			return err
		}
		return s.audit(ctx, tx, u, now, proposalID, "proposal.realize", map[string]any{"item": it.Name, "kind": d.Kind, "qty": d.Qty})
	})
	return msg, err
}

// CancelLog membatalkan catatan realisasi yang salah input.
func (s *Service) CancelLog(ctx context.Context, u *rbac.User, proposalID, logID int64) (string, error) {
	var msg string
	err := s.inTx(ctx, proposalID, func(tx *sql.Tx, now time.Time) error {
		var it Item
		var kind string
		var qty int
		err := tx.QueryRowContext(ctx, `SELECT i.id, i.name, i.unit, i.received_qty, i.distributed_qty, l.kind, l.qty
			FROM proposal_item_logs l JOIN proposal_items i ON i.id = l.item_id
			WHERE l.id = ? AND i.proposal_id = ? FOR UPDATE`, logID, proposalID).Scan(&it.ID, &it.Name, &it.Unit, &it.Received, &it.Distributed, &kind, &qty)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		col := "distributed_qty"
		if kind == LogReceived {
			col = "received_qty"
			if it.Received-qty < it.Distributed {
				msg = fmt.Sprintf("%s: %d %s sudah diserahkan. Batalkan catatan penyerahannya dulu.", it.Name, it.Distributed, it.Unit)
				return nil
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE proposal_items SET `+col+` = `+col+` - ?, updated_at = ? WHERE id = ?`, qty, now, it.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM proposal_item_logs WHERE id = ?`, logID); err != nil {
			return err
		}
		return s.audit(ctx, tx, u, now, proposalID, "proposal.realize_cancel", map[string]any{"item": it.Name, "kind": kind, "qty": qty})
	})
	return msg, err
}

// inTx menjalankan fn dalam transaksi dengan kajian terkunci, lalu menghitung ulang statusnya.
func (s *Service) inTx(ctx context.Context, proposalID int64, fn func(*sql.Tx, time.Time) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM proposals WHERE id = ? FOR UPDATE`, proposalID).Scan(&id); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	now := s.clock.Now()
	if err := fn(tx, now); err != nil {
		return err
	}
	if _, err := refresh(ctx, tx, proposalID, now); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) audit(ctx context.Context, tx *sql.Tx, u *rbac.User, now time.Time, proposalID int64, action string, after map[string]any) error {
	return audit.Record(ctx, tx, now, audit.Entry{Action: action, EntityType: "proposals", EntityID: proposalID, ActorUserID: u.ID, After: after})
}
