package dashboard

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"sikat/internal/rbac"
)

// ongoingLimit: jumlah baris kajian/kegiatan yang ditampilkan di beranda.
const ongoingLimit = 6

// StatusCount adalah jumlah data per status (untuk tautan filter).
type StatusCount struct {
	Status string
	Count  int
}

// OngoingKajian adalah kajian yang belum selesai direalisasikan.
type OngoingKajian struct {
	ID          int64
	Title       string
	Realization string
	Qty         int
	Distributed int
	Department  sql.NullString
	CreatedAt   time.Time
}

// No adalah nomor tampilan kajian.
func (k OngoingKajian) No() string { return fmt.Sprintf("KJN-%05d", k.ID) }

// OngoingActivity adalah kegiatan yang direncanakan atau sedang berlangsung.
type OngoingActivity struct {
	ID       int64
	No       string
	Title    string
	Status   string
	Date     time.Time
	LeadName sql.NullString
}

// OngoingView: kajian dan kegiatan yang masih berjalan, tampil di beranda.
type OngoingView struct {
	ShowKajian    bool
	KajianCounts  []StatusCount // PLANNED, PARTIAL, DELIVERED
	KajianTotal   int
	Kajian        []OngoingKajian
	ShowActivity  bool
	ActivityAll   bool          // kegiatan semua petugas (bukan hanya milik sendiri)
	ActCounts     []StatusCount // PLANNED, IN_PROGRESS
	ActivityTotal int
	Activities    []OngoingActivity
}

// ongoing mengisi kajian (Kepala Instalasi) dan kegiatan (Kepala: semua; lainnya: miliknya)
// yang belum selesai. Nil bila role tidak melihat keduanya.
func (h *Handler) ongoing(ctx context.Context, u *rbac.User) (*OngoingView, error) {
	v := OngoingView{
		ShowKajian:   u.Has(rbac.PermProposalManage),
		ShowActivity: u.Has(rbac.PermActivityCreate) || u.Has(rbac.PermActivityView),
		ActivityAll:  u.Has(rbac.PermActivityView), // Kepala Instalasi; lainnya hanya kegiatan sendiri
	}
	if !v.ShowKajian && !v.ShowActivity {
		return nil, nil
	}
	if v.ShowKajian {
		counts, total, err := statusCounts(ctx, h.DB, `SELECT realization, COUNT(*) FROM proposals WHERE realization <> 'DONE' GROUP BY realization`,
			[]string{"PLANNED", "PARTIAL", "DELIVERED"})
		if err != nil {
			return nil, err
		}
		v.KajianCounts, v.KajianTotal = counts, total
		// Yang paling lama menunggu lebih dulu.
		rows, err := h.DB.QueryContext(ctx, `
			SELECT p.id, p.title, p.realization, COALESCE(SUM(i.qty), 0), COALESCE(SUM(i.distributed_qty), 0), d.name, p.created_at
			  FROM proposals p
			  LEFT JOIN proposal_items i ON i.proposal_id = p.id
			  LEFT JOIN departments d ON d.id = p.department_id
			 WHERE p.realization <> 'DONE'
			 GROUP BY p.id, p.title, p.realization, d.name, p.created_at
			 ORDER BY FIELD(p.realization, 'DELIVERED', 'PARTIAL', 'PLANNED'), p.created_at, p.id
			 LIMIT ?`, ongoingLimit)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var k OngoingKajian
			if err := rows.Scan(&k.ID, &k.Title, &k.Realization, &k.Qty, &k.Distributed, &k.Department, &k.CreatedAt); err != nil {
				return nil, err
			}
			v.Kajian = append(v.Kajian, k)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	if v.ShowActivity {
		member, args := "", []any{}
		if !v.ActivityAll {
			member = " AND EXISTS (SELECT 1 FROM activity_members x WHERE x.activity_id = a.id AND x.user_id = ?)"
			args = append(args, u.ID)
		}
		counts, total, err := statusCounts(ctx, h.DB, `SELECT a.status, COUNT(*) FROM internal_activities a
			WHERE a.status IN ('PLANNED', 'IN_PROGRESS')`+member+` GROUP BY a.status`, []string{"PLANNED", "IN_PROGRESS"}, args...)
		if err != nil {
			return nil, err
		}
		v.ActCounts, v.ActivityTotal = counts, total
		// Berlangsung lebih dulu, lalu yang direncanakan paling dekat tanggalnya.
		rows, err := h.DB.QueryContext(ctx, `
			SELECT a.id, a.activity_no, a.title, a.status, a.activity_date, lu.full_name
			  FROM internal_activities a
			  LEFT JOIN activity_members lm ON lm.activity_id = a.id AND lm.role = 'LEAD'
			  LEFT JOIN users lu ON lu.id = lm.user_id
			 WHERE a.status IN ('PLANNED', 'IN_PROGRESS')`+member+`
			 ORDER BY FIELD(a.status, 'IN_PROGRESS', 'PLANNED'), a.activity_date, a.id
			 LIMIT ?`, append(args, ongoingLimit)...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var a OngoingActivity
			if err := rows.Scan(&a.ID, &a.No, &a.Title, &a.Status, &a.Date, &a.LeadName); err != nil {
				return nil, err
			}
			v.Activities = append(v.Activities, a)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return &v, nil
}

// statusCounts menghitung jumlah per status dengan urutan order (status tanpa data = 0).
func statusCounts(ctx context.Context, db *sql.DB, q string, order []string, args ...any) ([]StatusCount, int, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	got := map[string]int{}
	for rows.Next() {
		var s string
		var n int
		if err := rows.Scan(&s, &n); err != nil {
			return nil, 0, err
		}
		got[s] = n
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	out := make([]StatusCount, 0, len(order))
	total := 0
	for _, s := range order {
		out = append(out, StatusCount{Status: s, Count: got[s]})
		total += got[s]
	}
	return out, total, nil
}
