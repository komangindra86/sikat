// Package dashboard menampilkan halaman beranda sesuai role. Pada PHASE 1
// isinya ringkasan master data & perangkat; ringkasan tiket, SLA, dan kinerja
// ditambahkan pada fase terkait.
package dashboard

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"sikat/internal/assets"
	"sikat/internal/audit"
	"sikat/internal/maintenance"
	"sikat/internal/rbac"
	"sikat/internal/reports"
	"sikat/internal/reqctx"
	"sikat/internal/sla"
	"sikat/internal/tickets"
	"sikat/internal/web"
)

// Summary adalah angka ringkasan dari database.
type Summary struct {
	ActiveUsers   int
	Departments   int
	Rooms         int
	AssetsTotal   int
	AssetsByState []assets.StatusCount
	ITCategories  int
	TicketKinds   int
	RecentAudit   []audit.Log
	Tickets       tickets.Summary
	ShowTickets   bool
	Alerts        []maintenance.Alert
	ShowAlerts    bool
	SLA           sla.Counts
	ShowSLA       bool
	// Dashboard per role (PHASE 7); hanya satu yang terisi.
	Tech  *TechView
	Coord *CoordView
	Admin *AdminView
	// Ongoing: kajian belum selesai & kegiatan berjalan (nil bila role tidak melihatnya).
	Ongoing *OngoingView
}

// Handler menampilkan beranda.
type Handler struct {
	DB          *sql.DB
	Assets      *assets.Service
	Tickets     *tickets.Service
	Maintenance *maintenance.Service
	Reports     *reports.Service
	Renderer    *web.Renderer
	// WorkerLeader & PushEnabled untuk status sistem di dashboard admin.
	WorkerLeader func() bool
	PushEnabled  func() bool
	// SimrsRooms: master ruangan bersumber API SIMRS (status integrasi).
	SimrsRooms func(ctx context.Context) bool
}

func count(ctx context.Context, db *sql.DB, q string) (int, error) {
	var n int
	err := db.QueryRowContext(ctx, q).Scan(&n)
	return n, err
}

func (h *Handler) summary(ctx context.Context, u *rbac.User) (Summary, error) {
	var s Summary
	queries := []struct {
		dst *int
		q   string
	}{
		{&s.ActiveUsers, `SELECT COUNT(*) FROM users WHERE is_active = TRUE`},
		{&s.Departments, `SELECT COUNT(*) FROM departments WHERE is_active = TRUE`},
		{&s.Rooms, `SELECT COUNT(*) FROM rooms WHERE is_active = TRUE`},
		{&s.ITCategories, `SELECT COUNT(*) FROM it_categories WHERE is_active = TRUE`},
		{&s.TicketKinds, `SELECT COUNT(*) FROM ticket_categories WHERE is_active = TRUE`},
	}
	for _, q := range queries {
		n, err := count(ctx, h.DB, q.q)
		if err != nil {
			return s, err
		}
		*q.dst = n
	}
	byState, err := h.Assets.StatusCounts(ctx)
	if err != nil {
		return s, err
	}
	s.AssetsByState = byState
	for _, b := range byState {
		if b.Status != assets.StatusDisposed {
			s.AssetsTotal += b.Count
		}
	}
	if u.Has(rbac.PermTicketQueue) && h.Tickets != nil {
		ts, err := h.Tickets.Summary(ctx, u.ID)
		if err != nil {
			return s, err
		}
		s.Tickets, s.ShowTickets = ts, true
	}
	if u.Has(rbac.PermSLAView) && h.Tickets != nil {
		c, err := h.Tickets.SLA().Summary(ctx)
		if err != nil {
			return s, err
		}
		s.SLA, s.ShowSLA = c, true
	}
	if u.Has(rbac.PermMaintenanceReview) && h.Maintenance != nil {
		al, err := h.Maintenance.Alerts(ctx, true, 5)
		if err != nil {
			return s, err
		}
		s.Alerts, s.ShowAlerts = al, true
	}
	now := time.Now()
	if h.Reports != nil {
		now = h.Reports.Now()
	}
	switch u.RoleCode {
	case rbac.RoleTechnician:
		if h.Tickets != nil {
			v, err := h.techView(ctx, u, now)
			if err != nil {
				return s, err
			}
			s.Tech = &v
		}
	case rbac.RoleCoordinator:
		if h.Tickets != nil && h.Reports != nil {
			v, err := h.coordView(ctx, u, now)
			if err != nil {
				return s, err
			}
			s.Coord = &v
		}
	case rbac.RoleAdmin:
		v, err := h.adminView(ctx)
		if err != nil {
			return s, err
		}
		s.Admin = &v
	case rbac.RoleHead:
		// Kepala Instalasi: ringkasan pekerjaan seluruh bidang + status sistem.
		if h.Tickets != nil && h.Reports != nil {
			v, err := h.coordView(ctx, u, now)
			if err != nil {
				return s, err
			}
			v.Head = true
			s.Coord = &v
		}
		v, err := h.adminView(ctx)
		if err != nil {
			return s, err
		}
		s.Admin = &v
	}
	if s.Ongoing, err = h.ongoing(ctx, u); err != nil {
		return s, err
	}
	if u.Has(rbac.PermAuditView) {
		logs, _, err := audit.List(ctx, h.DB, audit.Filter{Limit: 8})
		if err != nil {
			return s, err
		}
		s.RecentAudit = logs
	}
	return s, nil
}

// Home menampilkan beranda.
func (h *Handler) Home(w http.ResponseWriter, r *http.Request) {
	u := reqctx.UserFrom(r.Context())
	s, err := h.summary(r.Context(), u)
	if err != nil {
		h.Renderer.ServerError(w, r, err)
		return
	}
	h.Renderer.Render(w, r, http.StatusOK, "dashboard/home", web.Page{Title: "Beranda", Nav: "home", Data: s})
}

// AuditHandler menampilkan jejak audit untuk Admin IT.
type AuditHandler struct {
	DB       *sql.DB
	Renderer *web.Renderer
}

type auditData struct {
	Logs   []audit.Log
	Pager  web.Pager
	Action string
}

// List menampilkan log audit.
func (h *AuditHandler) List(w http.ResponseWriter, r *http.Request) {
	pager := web.NewPager(r, 50)
	action := r.URL.Query().Get("action")
	logs, total, err := audit.List(r.Context(), h.DB, audit.Filter{Action: action, Limit: pager.PerPage, Offset: pager.Offset()})
	if err != nil {
		h.Renderer.ServerError(w, r, err)
		return
	}
	pager.Total = total
	h.Renderer.Render(w, r, http.StatusOK, "dashboard/audit", web.Page{
		Title: "Jejak Audit", Nav: "audit", Data: auditData{Logs: logs, Pager: pager, Action: action},
	})
}
