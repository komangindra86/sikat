package reports

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"time"

	"sikat/internal/rbac"
	"sikat/internal/web"
)

// FRealisasi: filter status realisasi kajian (query "realisasi").
const FRealisasi = "realisasi"

// defPerm: laporan yang hanya boleh dibuka role tertentu (selain hak laporan umum).
var defPerm = map[string]rbac.Permission{
	"kajian":      rbac.PermProposalManage,
	"kajian-unit": rbac.PermProposalManage,
}

// AllowedFor memeriksa apakah pengguna boleh membuka laporan ini.
func (d Def) AllowedFor(u *rbac.User) bool {
	p, ok := defPerm[d.Slug]
	return !ok || u.Has(p)
}

var realizationOrder = []string{"PLANNED", "PARTIAL", "DELIVERED", "DONE"}

// kajianCond: kajian yang diinput pada periode. Alias "p".
func (f Filter) kajianCond() *cond {
	c := &cond{}
	c.add("p.created_at >= ? AND p.created_at < ?", f.Start, f.End)
	if f.DepartmentID > 0 {
		c.add("p.department_id = ?", f.DepartmentID)
	}
	if f.Realization != "" {
		c.add("p.realization = ?", f.Realization)
	}
	return c
}

// runKajian: satu baris per barang yang diminta (kajian tanpa rincian = satu baris).
func runKajian(ctx context.Context, s *Service, f Filter) (Table, error) {
	t := Table{Columns: []Column{
		{"No. kajian", KindText, 9}, {"Tanggal", KindDate, 8}, {"Judul", KindText, 18}, {"Jenis", KindText, 9}, {"Unit pengusul", KindText, 12},
		{"Tiket asal", KindText, 10}, {"Barang", KindText, 14}, {"Diminta", KindInt, 7}, {"Datang", KindInt, 7}, {"Diserahkan", KindInt, 8},
		{"Belum datang", KindInt, 8}, {"Status realisasi", KindText, 11},
	}}
	c := f.kajianCond()
	rows, err := s.db.QueryContext(ctx, `
		SELECT p.id, p.created_at, p.title, p.kind, d.name, p.ticket_id, tk.ticket_no, p.realization,
		       i.name, i.unit, i.qty, i.received_qty, i.distributed_qty
		  FROM proposals p
		  LEFT JOIN departments d ON d.id = p.department_id
		  LEFT JOIN tickets tk ON tk.id = p.ticket_id
		  LEFT JOIN proposal_items i ON i.proposal_id = p.id
		 WHERE `+c.where()+` ORDER BY p.created_at DESC, p.id DESC, i.id LIMIT ?`, append(c.args, MaxRows)...)
	if err != nil {
		return t, err
	}
	defer rows.Close()
	seen := map[int64]string{}
	var qty, rcv, dist int
	for rows.Next() {
		var id int64
		var created time.Time
		var title, kind, real string
		var dept, ticketNo, item, unit sql.NullString
		var ticketID sql.NullInt64
		var q, r, d sql.NullInt64
		if err := rows.Scan(&id, &created, &title, &kind, &dept, &ticketID, &ticketNo, &real, &item, &unit, &q, &r, &d); err != nil {
			return t, err
		}
		seen[id] = real
		no := text(fmt.Sprintf("KJN-%05d", id))
		no.Link = fmt.Sprintf("/app/kajian/%d#realisasi", id)
		tk := nullText(ticketNo)
		if ticketID.Valid {
			tk.Link = fmt.Sprintf("/app/tickets/%d", ticketID.Int64)
		}
		row := []Cell{no, dateCell(created), text(title), text(web.Label("proposal_kind", kind)), nullText(dept), tk}
		if item.Valid {
			qty += int(q.Int64)
			rcv += int(r.Int64)
			dist += int(d.Int64)
			row = append(row, text(item.String+" ("+unit.String+")"), intCell(int(q.Int64)), intCell(int(r.Int64)), intCell(int(d.Int64)),
				intCell(int(q.Int64-r.Int64)))
		} else {
			row = append(row, text("Rincian belum diisi"), Cell{Text: "–"}, Cell{Text: "–"}, Cell{Text: "–"}, Cell{Text: "–"})
		}
		t.Rows = append(t.Rows, append(row, text(web.Label("proposal_realization", real))))
	}
	if err := rows.Err(); err != nil {
		return t, err
	}
	byStatus := map[string]int{}
	for _, st := range seen {
		byStatus[st]++
	}
	t.Totals = []Cell{text("Total"), {}, {}, {}, {}, {}, text(fmt.Sprintf("%d kajian", len(seen))), intCell(qty), intCell(rcv), intCell(dist), intCell(qty - rcv), {}}
	t.Metrics = []Metric{
		{"Kajian", formatInt(int64(len(seen))), ""},
		{"Belum terealisasi", formatInt(int64(byStatus["PLANNED"])), "amber"},
		{"Sebagian / menunggu distribusi", formatInt(int64(byStatus["PARTIAL"] + byStatus["DELIVERED"])), "orange"},
		{"Selesai", formatInt(int64(byStatus["DONE"])), "green"},
	}
	t.Notes = []string{
		"Periode berdasarkan tanggal kajian diinput. Satu baris per barang yang diminta; jumlah datang dan diserahkan sesuai catatan realisasi saat ini.",
		"Status realisasi: Belum terealisasi = belum ada barang datang; Terealisasi sebagian = sebagian datang; Menunggu distribusi = semua datang, belum semuanya diserahkan; Selesai = semua sudah diserahkan ke user.",
	}
	return t, nil
}

// runKajianUnit: rekap kajian per unit pengusul.
func runKajianUnit(ctx context.Context, s *Service, f Filter) (Table, error) {
	t := Table{Columns: []Column{
		{"Unit pengusul", KindText, 16}, {"Kajian", KindInt, 7}, {"Belum terealisasi", KindInt, 9}, {"Terealisasi sebagian", KindInt, 9},
		{"Menunggu distribusi", KindInt, 9}, {"Selesai", KindInt, 7}, {"Barang diminta", KindInt, 8}, {"Barang diserahkan", KindInt, 9},
		{"Terpenuhi", KindPct, 8},
	}}
	c := f.kajianCond()
	rows, err := s.db.QueryContext(ctx, `
		SELECT COALESCE(d.name, ''), p.realization, COUNT(*), COALESCE(SUM(pi.q), 0), COALESCE(SUM(pi.d), 0)
		  FROM proposals p
		  LEFT JOIN departments d ON d.id = p.department_id
		  LEFT JOIN (SELECT proposal_id, SUM(qty) q, SUM(distributed_qty) d FROM proposal_items GROUP BY proposal_id) pi ON pi.proposal_id = p.id
		 WHERE `+c.where()+` GROUP BY d.name, p.realization`, c.args...)
	if err != nil {
		return t, err
	}
	defer rows.Close()
	type agg struct {
		status    map[string]int
		n, q, dst int
	}
	units := map[string]*agg{}
	tot := &agg{status: map[string]int{}}
	for rows.Next() {
		var unit, real string
		var n, q, d int
		if err := rows.Scan(&unit, &real, &n, &q, &d); err != nil {
			return t, err
		}
		if unit == "" {
			unit = "Tanpa unit / seluruh rumah sakit"
		}
		a := units[unit]
		if a == nil {
			a = &agg{status: map[string]int{}}
			units[unit] = a
		}
		for _, x := range []*agg{a, tot} {
			x.status[real] += n
			x.n += n
			x.q += q
			x.dst += d
		}
	}
	if err := rows.Err(); err != nil {
		return t, err
	}
	names := make([]string, 0, len(units))
	for k := range units {
		names = append(names, k)
	}
	sort.Slice(names, func(i, j int) bool {
		if units[names[i]].n != units[names[j]].n {
			return units[names[i]].n > units[names[j]].n
		}
		return names[i] < names[j]
	})
	line := func(label string, a *agg) []Cell {
		row := []Cell{text(label), intCell(a.n)}
		for _, st := range realizationOrder {
			row = append(row, intCell(a.status[st]))
		}
		return append(row, intCell(a.q), intCell(a.dst), pctCell(a.dst, a.q))
	}
	for _, k := range names {
		t.Rows = append(t.Rows, line(k, units[k]))
	}
	if len(names) > 0 {
		t.Totals = line("Total", tot)
	}
	t.Metrics = []Metric{
		{"Kajian", formatInt(int64(tot.n)), ""},
		{"Unit pengusul", formatInt(int64(len(names))), ""},
		{"Selesai", formatInt(int64(tot.status["DONE"])), "green"},
		{"Barang terpenuhi", pctCell(tot.dst, tot.q).Text, ""},
	}
	t.Notes = []string{"Periode berdasarkan tanggal kajian diinput. Terpenuhi = barang yang sudah diserahkan ke user dibanding barang yang diminta."}
	return t, nil
}
