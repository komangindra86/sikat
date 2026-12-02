package integration

import (
	"fmt"
	"net/http"
	"strconv"

	"sikat/internal/reqctx"
	"sikat/internal/web"
)

// Unit adalah pilihan unit SIKAT di halaman pemetaan.
type Unit struct {
	ID   int64
	Name string
}

type simrsRoomsData struct {
	Configured bool   // API ruangan SIMRS dikonfigurasi
	Active     bool   // master ruangan bersumber SIMRS
	FetchError string // API gagal diakses
	Depts      []SimrsDepartment
	Units      []Unit
	Status     *Status
	Form       map[string]string
	TotalRooms int
	Mapped     int // departemen terpetakan
	Skipped    int // ruangan dari departemen yang belum dipetakan
}

func (h *Handler) units(r *http.Request) ([]Unit, error) {
	rows, err := h.Service.db.QueryContext(r.Context(), `SELECT id, name FROM departments WHERE is_active = TRUE ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Unit
	for rows.Next() {
		var u Unit
		if err := rows.Scan(&u.ID, &u.Name); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (h *Handler) renderSimrsRooms(w http.ResponseWriter, r *http.Request, status int, form map[string]string, errs map[string]string) {
	ctx := r.Context()
	d := simrsRoomsData{Configured: h.Ruang != nil, Active: h.Service.RoomsFromSimrs(ctx), Form: form}
	if d.Form == nil {
		d.Form = map[string]string{}
	}
	sts, err := h.Service.Statuses(ctx)
	if err != nil {
		h.Renderer.ServerError(w, r, err)
		return
	}
	for i := range sts {
		if sts[i].Entity == EntityRoom {
			d.Status = &sts[i]
		}
	}
	if d.Units, err = h.units(r); err != nil {
		h.Renderer.ServerError(w, r, err)
		return
	}
	if d.Configured {
		depts, err := h.Service.SimrsDepartments(ctx, h.Ruang)
		if err != nil {
			d.FetchError = err.Error()
		}
		d.Depts = depts
		for _, x := range depts {
			d.TotalRooms += len(x.Rooms)
			if x.Mapped() {
				d.Mapped++
			} else {
				d.Skipped += len(x.Rooms)
			}
			key := "unit_" + strconv.FormatInt(x.ID, 10)
			if _, ok := d.Form[key]; !ok && x.UnitID != 0 {
				d.Form[key] = strconv.FormatInt(x.UnitID, 10)
			}
		}
	}
	h.Renderer.Render(w, r, status, "integrations/simrs_rooms", web.Page{Title: "Ruangan dari SIMRS", Nav: "master", Errors: errs, Data: d})
}

func (h *Handler) simrsRooms(w http.ResponseWriter, r *http.Request) {
	h.renderSimrsRooms(w, r, http.StatusOK, nil, nil)
}

// saveSimrsRooms menyimpan pemetaan departemen SIMRS → unit SIKAT, lalu langsung
// menyinkronkan ruangan.
func (h *Handler) saveSimrsRooms(w http.ResponseWriter, r *http.Request) {
	if h.Ruang == nil {
		h.Renderer.Error(w, r, http.StatusNotFound, "")
		return
	}
	ctx := r.Context()
	depts, err := h.Service.SimrsDepartments(ctx, h.Ruang)
	if err != nil {
		h.Renderer.Redirect(w, r, "/app/integrations/simrs-ruangan", "error", "Daftar ruangan SIMRS tidak bisa diambil: "+err.Error())
		return
	}
	choices := map[int64]DepartmentChoice{}
	for _, x := range depts {
		key := strconv.FormatInt(x.ID, 10)
		unit, _ := strconv.ParseInt(r.PostFormValue("unit_"+key), 10, 64)
		choices[x.ID] = DepartmentChoice{UnitID: unit, NewUnit: r.PostFormValue("new_" + key)}
	}
	user := reqctx.UserFrom(ctx)
	errs, err := h.Service.SaveDepartmentMap(ctx, user.ID, choices)
	if err != nil {
		h.Renderer.ServerError(w, r, err)
		return
	}
	if len(errs) > 0 {
		fe := map[string]string{}
		for id, msg := range errs {
			fe["unit_"+strconv.FormatInt(id, 10)] = msg
		}
		h.renderSimrsRooms(w, r, http.StatusUnprocessableEntity, web.FormValues(r), fe)
		return
	}
	if !h.Service.RoomsFromSimrs(ctx) {
		h.Renderer.Redirect(w, r, "/app/integrations/simrs-ruangan", "success", "Pemetaan disimpan.")
		return
	}
	logID, err := h.Service.Sync(ctx, EntityRoom, "MANUAL", user.ID)
	if err != nil {
		h.Renderer.Redirect(w, r, "/app/integrations/simrs-ruangan", "error", "Pemetaan disimpan, tetapi sinkron ruangan gagal: "+err.Error())
		return
	}
	l, err := h.Service.Log(ctx, logID)
	if err != nil {
		h.Renderer.ServerError(w, r, err)
		return
	}
	msg := fmt.Sprintf("Pemetaan disimpan dan ruangan disinkronkan: %d ditambah, %d diperbarui, %d dinonaktifkan.", l.Inserted, l.Updated, l.Deactivated)
	kind := "success"
	if l.Failed > 0 || l.Conflicts > 0 {
		kind = "error"
		msg += fmt.Sprintf(" %d baris perlu dicek di log sinkronisasi.", l.Failed+l.Conflicts)
	}
	h.Renderer.Redirect(w, r, "/app/integrations/simrs-ruangan", kind, msg)
}
