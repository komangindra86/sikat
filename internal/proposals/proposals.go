// Package proposals menyimpan arsip kajian kebutuhan perangkat/sistem baru.
// Kajian diinput oleh Kepala Instalasi IT, boleh berasal dari tiket permintaan
// perangkat/sistem baru, dan langsung tersimpan sebagai arsip beserta dokumennya.
// Tidak ada alur persetujuan di SIKAT.
package proposals

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"sikat/internal/attachments"
	"sikat/internal/audit"
	"sikat/internal/clock"
	"sikat/internal/rbac"
	"sikat/internal/web"
)

// MaxFileBytes: batas ukuran dokumen kajian.
const MaxFileBytes = 10 << 20

// ErrNotFound: kajian (atau tiket asalnya) tidak ditemukan.
var ErrNotFound = errors.New("kajian tidak ditemukan")

// Proposal adalah satu kajian.
type Proposal struct {
	ID             int64
	Kind           string
	Title          string
	Summary        string
	Realization    string // PLANNED/PARTIAL/DELIVERED/DONE
	ItemsQty       int    // total barang diminta
	ItemsReceived  int
	ItemsDelivered int // total sudah diserahkan
	DepartmentID   sql.NullInt64
	DepartmentName sql.NullString
	RequesterName  sql.NullString
	Link           sql.NullString // tautan pendukung (opsional, http/https)
	TicketID       sql.NullInt64
	TicketNo       sql.NullString
	FileKey        string
	FileName       string
	FileMime       string
	FileSize       int64
	CreatedByName  sql.NullString
	CreatedAt      time.Time
}

// No adalah nomor tampilan kajian.
func (p Proposal) No() string { return fmt.Sprintf("KJN-%05d", p.ID) }

// SizeText adalah ukuran dokumen yang mudah dibaca ("850 KB", "2,4 MB").
func (p Proposal) SizeText() string { return SizeText(p.FileSize) }

// SizeText memformat ukuran file dalam KB/MB (desimal koma).
func SizeText(n int64) string {
	if n < 1<<20 {
		kb := (n + 1023) / 1024
		return strconv.FormatInt(kb, 10) + " KB"
	}
	return strings.Replace(strconv.FormatFloat(float64(n)/(1<<20), 'f', 1, 64), ".", ",", 1) + " MB"
}

// Draft adalah isian form kajian.
type Draft struct {
	Kind          string
	Title         string
	Summary       string
	DepartmentID  int64 // unit pengusul (opsional)
	RequesterName string
	Link          string // tautan pendukung (opsional)
	TicketID      int64  // tiket permintaan asal (opsional)
	Items         []ItemDraft
}

// ParseDraft membaca isian form kajian. form berisi nilai untuk diisi ulang.
func ParseDraft(get func(string) string) (Draft, map[string]string, map[string]string) {
	form := map[string]string{}
	for _, k := range []string{"kind", "title", "summary", "department_id", "requester_name", "link", "ticket_id"} {
		form[k] = strings.TrimSpace(get(k))
	}
	errs := map[string]string{}
	d := Draft{Kind: form["kind"], Title: form["title"], Summary: form["summary"], RequesterName: form["requester_name"]}
	if !web.ValidLabel("proposal_kind", d.Kind) {
		errs["kind"] = "Pilih jenis kebutuhan."
	}
	text := func(field, v, empty string, max int) {
		switch {
		case v == "" && empty != "":
			errs[field] = empty
		case utf8.RuneCountInString(v) > max:
			errs[field] = fmt.Sprintf("Maksimal %d karakter.", max)
		}
	}
	text("title", d.Title, "Isi judul kajian.", 200)
	text("summary", d.Summary, "Isi ringkasan kebutuhan.", 2000)
	text("requester_name", d.RequesterName, "", 120)
	var msg string
	if d.Link, msg = CleanLink(form["link"]); msg != "" {
		errs["link"] = msg
	}
	d.DepartmentID, _ = strconv.ParseInt(form["department_id"], 10, 64)
	d.TicketID, _ = strconv.ParseInt(form["ticket_id"], 10, 64)
	return d, form, errs
}

// MaxLinkLen adalah panjang maksimal tautan kajian.
const MaxLinkLen = 500

// CleanLink memeriksa tautan kajian: kosong boleh; selain itu harus alamat http/https
// lengkap. Mengembalikan tautan yang sudah dirapikan atau pesan kesalahan.
func CleanLink(raw string) (string, string) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", ""
	}
	if !strings.Contains(v, "://") {
		v = "https://" + v
	}
	u, err := url.Parse(v)
	switch {
	case utf8.RuneCountInString(v) > MaxLinkLen:
		return "", fmt.Sprintf("Tautan maksimal %d karakter.", MaxLinkLen)
	case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || strings.ContainsAny(v, " \t\n"):
		return "", "Isi tautan lengkap, mis. https://drive.google.com/…"
	}
	return v, ""
}

// SetLink mengisi, mengubah, atau menghapus (kosong) tautan kajian. Pesan untuk
// pengguna dikembalikan bila tautan tidak valid.
func (s *Service) SetLink(ctx context.Context, u *rbac.User, id int64, raw string) (string, error) {
	link, msg := CleanLink(raw)
	if msg != "" {
		return msg, nil
	}
	err := s.inTx(ctx, id, func(tx *sql.Tx, now time.Time) error {
		var before sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT link FROM proposals WHERE id = ?`, id).Scan(&before); err != nil {
			return err
		}
		if before.String == link {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE proposals SET link = ?, updated_at = ? WHERE id = ?`, nullStr(link), now, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "proposal.link_change", EntityType: "proposals", EntityID: id, ActorUserID: u.ID,
			Before: map[string]any{"link": nullStr(before.String)}, After: map[string]any{"link": nullStr(link)}})
	})
	return "", err
}

// Option adalah pilihan dropdown.
type Option struct {
	ID    int64
	Label string
}

// Service mengelola kajian.
type Service struct {
	db    *sql.DB
	clock clock.Clock
	store attachments.Store
}

// NewService membuat Service. store: folder dokumen kajian.
func NewService(db *sql.DB, c clock.Clock, store attachments.Store) *Service {
	return &Service{db: db, clock: c, store: store}
}

// Store adalah penyimpanan dokumen kajian.
func (s *Service) Store() attachments.Store { return s.store }

// Departments mengembalikan unit aktif untuk pilihan unit pengusul, ditambah unit
// include (unit kajian saat ini, walau sudah nonaktif) bila diisi.
func (s *Service) Departments(ctx context.Context, include int64) ([]Option, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name FROM departments WHERE is_active = TRUE OR id = ? ORDER BY name`, include)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Option
	for rows.Next() {
		var o Option
		if err := rows.Scan(&o.ID, &o.Label); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// SetDepartment mengisi atau mengubah unit pengusul kajian (0 = tanpa unit / seluruh
// rumah sakit). Unit baru harus aktif. Pesan untuk pengguna dikembalikan bila ditolak.
func (s *Service) SetDepartment(ctx context.Context, u *rbac.User, id, deptID int64) (string, error) {
	var msg string
	err := s.inTx(ctx, id, func(tx *sql.Tx, now time.Time) error {
		var before sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT department_id FROM proposals WHERE id = ?`, id).Scan(&before); err != nil {
			return err
		}
		if before.Int64 == deptID {
			return nil // tidak ada perubahan
		}
		if deptID > 0 {
			var n int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM departments WHERE id = ? AND is_active = TRUE`, deptID).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				msg = "Unit tidak ditemukan atau sudah tidak aktif."
				return nil
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE proposals SET department_id = ?, updated_at = ? WHERE id = ?`, nullInt(deptID), now, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "proposal.unit_change", EntityType: "proposals", EntityID: id, ActorUserID: u.ID,
			Before: map[string]any{"department_id": nullInt(before.Int64)}, After: map[string]any{"department_id": nullInt(deptID)}})
	})
	return msg, err
}

// Source adalah tiket permintaan asal kajian.
type Source struct {
	TicketID int64
	TicketNo string
	Category string
}

// FromTicket menyiapkan isian kajian dari tiket permintaan: jenis kebutuhan dari jenis
// gangguan, judul & ringkasan dari isian pelapor, unit dan nama pelapor sebagai pengusul.
func (s *Service) FromTicket(ctx context.Context, ticketID int64) (Source, map[string]string, error) {
	var src Source
	var kind, dept, reporter sql.NullString
	var desc string
	err := s.db.QueryRowContext(ctx, `
		SELECT t.id, t.ticket_no, tc.name, tc.proposal_kind, t.description, COALESCE(t.department_id, t.reporter_department_id), t.reporter_name
		  FROM tickets t JOIN ticket_categories tc ON tc.id = t.ticket_category_id
		 WHERE t.id = ?`, ticketID).Scan(&src.TicketID, &src.TicketNo, &src.Category, &kind, &desc, &dept, &reporter)
	if errors.Is(err, sql.ErrNoRows) {
		return src, nil, ErrNotFound
	}
	if err != nil {
		return src, nil, err
	}
	title := strings.TrimSpace(strings.SplitN(desc, "\n", 2)[0])
	if utf8.RuneCountInString(title) > 120 {
		title = string([]rune(title)[:117]) + "…"
	}
	form := map[string]string{"kind": kind.String, "title": title, "summary": desc,
		"department_id": dept.String, "requester_name": reporter.String, "ticket_id": strconv.FormatInt(src.TicketID, 10)}
	return src, form, nil
}

// File adalah dokumen kajian yang sudah diperiksa.
type File struct {
	Data []byte
	Name string // nama asli (sudah dibersihkan)
	Ext  string
	Mime string
}

// Jenis dokumen yang diterima: ekstensi → (MIME, tanda awal file).
var docTypes = map[string]struct {
	mime  string
	magic []byte
}{
	"pdf":  {"application/pdf", []byte("%PDF-")},
	"docx": {"application/vnd.openxmlformats-officedocument.wordprocessingml.document", []byte("PK\x03\x04")},
	"xlsx": {"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", []byte("PK\x03\x04")},
	"doc":  {"application/msword", []byte("\xD0\xCF\x11\xE0\xA1\xB1\x1A\xE1")},
	"xls":  {"application/vnd.ms-excel", []byte("\xD0\xCF\x11\xE0\xA1\xB1\x1A\xE1")},
}

// Accept adalah nilai atribut accept input file.
const Accept = ".pdf,.doc,.docx,.xls,.xlsx"

// ReadFile membaca dan memeriksa dokumen kajian dari form. Mengembalikan pesan
// untuk pemohon bila dokumen ditolak (kosong, terlalu besar, atau bukan PDF/Word/Excel).
func ReadFile(fh *multipart.FileHeader) (File, string, error) {
	if fh == nil || fh.Size == 0 {
		return File{}, "Lampirkan dokumen kajian (PDF, Word, atau Excel).", nil
	}
	if fh.Size > MaxFileBytes {
		return File{}, fmt.Sprintf("Dokumen melebihi %d MB. Perkecil ukurannya (mis. simpan ulang sebagai PDF).", MaxFileBytes>>20), nil
	}
	name := cleanName(fh.Filename)
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
	t, ok := docTypes[ext]
	if !ok {
		return File{}, "Dokumen harus berupa PDF, Word (.doc/.docx), atau Excel (.xls/.xlsx).", nil
	}
	f, err := fh.Open()
	if err != nil {
		return File{}, "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	if err != nil {
		return File{}, "", err
	}
	if int64(len(data)) > MaxFileBytes {
		return File{}, fmt.Sprintf("Dokumen melebihi %d MB.", MaxFileBytes>>20), nil
	}
	if !bytes.HasPrefix(data, t.magic) {
		return File{}, "Isi dokumen tidak sesuai dengan jenis filenya atau file rusak. Simpan ulang dokumen lalu coba lagi.", nil
	}
	return File{Data: data, Name: name, Ext: ext, Mime: t.mime}, "", nil
}

// cleanName mengambil nama file saja (tanpa folder) dan membuang karakter kontrol.
func cleanName(n string) string {
	n = strings.ReplaceAll(n, "\\", "/")
	if i := strings.LastIndexByte(n, '/'); i >= 0 {
		n = n[i+1:]
	}
	n = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '"' {
			return -1
		}
		return r
	}, strings.TrimSpace(n))
	if utf8.RuneCountInString(n) > 200 {
		ext := filepath.Ext(n)
		n = string([]rune(n)[:200-utf8.RuneCountInString(ext)]) + ext
	}
	if n == "" {
		n = "kajian"
	}
	return n
}

// Create menyimpan dokumen dan data kajian yang diinput Kepala Instalasi sebagai arsip.
func (s *Service) Create(ctx context.Context, u *rbac.User, d Draft, f File) (int64, map[string]string, error) {
	errs := map[string]string{}
	if d.DepartmentID > 0 {
		var n int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM departments WHERE id = ? AND is_active = TRUE`, d.DepartmentID).Scan(&n); err != nil {
			return 0, nil, err
		}
		if n == 0 {
			errs["department_id"] = "Unit tidak ditemukan atau sudah tidak aktif."
		}
	}
	if d.TicketID > 0 {
		var n int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM tickets WHERE id = ?`, d.TicketID).Scan(&n); err != nil {
			return 0, nil, err
		}
		if n == 0 {
			errs["ticket_id"] = "Tiket asal tidak ditemukan."
		}
	}
	if len(d.Items) == 0 {
		errs["items"] = "Isi minimal satu barang yang diminta."
	}
	if len(errs) > 0 {
		return 0, errs, nil
	}
	now := s.clock.Now()
	key, err := s.store.SaveExt(f.Data, now, f.Ext)
	if err != nil {
		return 0, nil, err
	}
	sum := sha256.Sum256(f.Data)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		s.store.Remove(key)
		return 0, nil, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `
		INSERT INTO proposals (kind, title, summary, department_id, ticket_id, requester_name, link,
		                       file_key, file_name, file_mime, file_size, file_sha256, created_by, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.Kind, d.Title, d.Summary, nullInt(d.DepartmentID), nullInt(d.TicketID), nullStr(d.RequesterName), nullStr(d.Link),
		key, f.Name, f.Mime, len(f.Data), sum[:], u.ID, now, now)
	if err != nil {
		s.store.Remove(key)
		return 0, nil, err
	}
	id, _ := res.LastInsertId()
	if err := insertItems(ctx, tx, id, d.Items, now); err != nil {
		s.store.Remove(key)
		return 0, nil, err
	}
	after := map[string]any{"kind": d.Kind, "title": d.Title, "file": f.Name, "items": len(d.Items)}
	if d.TicketID > 0 {
		after["ticket_id"] = d.TicketID
	}
	if err := audit.Record(ctx, tx, now, audit.Entry{Action: "proposal.create", EntityType: "proposals", EntityID: id,
		ActorUserID: u.ID, After: after}); err != nil {
		s.store.Remove(key)
		return 0, nil, err
	}
	if err := tx.Commit(); err != nil {
		s.store.Remove(key)
		return 0, nil, err
	}
	return id, nil, nil
}

const selectProposal = `
	SELECT p.id, p.kind, p.title, p.summary, p.realization, COALESCE(pi.q, 0), COALESCE(pi.r, 0), COALESCE(pi.d, 0), p.department_id, d.name, p.requester_name, p.link, p.ticket_id, t.ticket_no,
	       p.file_key, p.file_name, p.file_mime, p.file_size, u.full_name, p.created_at
	  FROM proposals p
	  LEFT JOIN (SELECT proposal_id, SUM(qty) q, SUM(received_qty) r, SUM(distributed_qty) d
	               FROM proposal_items GROUP BY proposal_id) pi ON pi.proposal_id = p.id
	  LEFT JOIN departments d ON d.id = p.department_id
	  LEFT JOIN tickets t ON t.id = p.ticket_id
	  LEFT JOIN users u ON u.id = p.created_by`

type scanner interface{ Scan(...any) error }

func scan(r scanner) (Proposal, error) {
	var p Proposal
	err := r.Scan(&p.ID, &p.Kind, &p.Title, &p.Summary, &p.Realization, &p.ItemsQty, &p.ItemsReceived, &p.ItemsDelivered, &p.DepartmentID, &p.DepartmentName, &p.RequesterName, &p.Link, &p.TicketID, &p.TicketNo,
		&p.FileKey, &p.FileName, &p.FileMime, &p.FileSize, &p.CreatedByName, &p.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

// Get mengambil kajian berdasarkan ID.
func (s *Service) Get(ctx context.Context, id int64) (Proposal, error) {
	return scan(s.db.QueryRowContext(ctx, selectProposal+` WHERE p.id = ?`, id))
}

// ByTicket mengembalikan kajian yang dibuat dari satu tiket (terbaru lebih dulu).
func (s *Service) ByTicket(ctx context.Context, ticketID int64) ([]Proposal, error) {
	return s.query(ctx, selectProposal+` WHERE p.ticket_id = ? ORDER BY p.id DESC`, ticketID)
}

func (s *Service) query(ctx context.Context, q string, args ...any) ([]Proposal, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Proposal
	for rows.Next() {
		p, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Filter untuk daftar kajian.
type Filter struct {
	Kind        string
	Realization string
	Search      string
}

// List mengembalikan kajian terbaru lebih dulu dan mengisi pager.Total.
func (s *Service) List(ctx context.Context, f Filter, pager *web.Pager) ([]Proposal, error) {
	where := []string{"1=1"}
	var args []any
	if web.ValidLabel("proposal_kind", f.Kind) {
		where = append(where, "p.kind = ?")
		args = append(args, f.Kind)
	}
	if web.ValidLabel("proposal_realization", f.Realization) {
		where = append(where, "p.realization = ?")
		args = append(args, f.Realization)
	}
	if q := strings.TrimSpace(f.Search); q != "" {
		like := "%" + strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(q) + "%"
		cond := "(p.title LIKE ? OR p.requester_name LIKE ? OR d.name LIKE ? OR p.summary LIKE ? OR t.ticket_no LIKE ?"
		args = append(args, like, like, like, like, like)
		if n, err := strconv.ParseInt(strings.TrimLeft(strings.TrimPrefix(strings.ToUpper(q), "KJN-"), "0"), 10, 64); err == nil && n > 0 {
			cond += " OR p.id = ?"
			args = append(args, n)
		}
		where = append(where, cond+")")
	}
	cond := " WHERE " + strings.Join(where, " AND ")
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM proposals p LEFT JOIN departments d ON d.id = p.department_id
		LEFT JOIN tickets t ON t.id = p.ticket_id`+cond, args...).Scan(&pager.Total); err != nil {
		return nil, err
	}
	return s.query(ctx, selectProposal+cond+` ORDER BY p.created_at DESC, p.id DESC LIMIT ? OFFSET ?`,
		append(args, pager.PerPage, pager.Offset())...)
}

func nullStr(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }
func nullInt(n int64) sql.NullInt64   { return sql.NullInt64{Int64: n, Valid: n != 0} }
