package proposals

import (
	"errors"
	"mime"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"sikat/internal/clock"
	"sikat/internal/reqctx"
	"sikat/internal/web"
)

// Handler melayani halaman Kajian untuk Kepala Instalasi IT.
type Handler struct {
	Service  *Service
	Renderer *web.Renderer
}

// Routes mendaftarkan rute /app/kajian.
func (h *Handler) Routes(r chi.Router) {
	r.Get("/", h.list)
	r.Get("/baru", h.newForm)
	r.Post("/", h.create)
	r.Get("/{id}", h.detail)
	r.Get("/{id}/dokumen", h.download)
	r.Post("/{id}/unit", h.setUnit)
	r.Post("/{id}/link", h.setLink)
	r.Post("/{id}/barang", h.addItem)
	r.Post("/{id}/barang/{item}/hapus", h.deleteItem)
	r.Post("/{id}/realisasi", h.record)
	r.Post("/{id}/realisasi/{log}/batal", h.cancelLog)
}

type listData struct {
	Items  []Proposal
	Filter Filter
	Pager  web.Pager
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	d := listData{Filter: Filter{Kind: q.Get("kind"), Realization: q.Get("status"), Search: q.Get("q")}, Pager: web.NewPager(r, 25)}
	var err error
	if d.Items, err = h.Service.List(r.Context(), d.Filter, &d.Pager); err != nil {
		h.Renderer.ServerError(w, r, err)
		return
	}
	h.Renderer.Render(w, r, http.StatusOK, "kajian/list", web.Page{Title: "Kajian kebutuhan", Nav: "kajian", Data: d})
}

type formData struct {
	Departments []Option
	Source      *Source
	Form        map[string]string
	Rows        []ItemRow
	MaxMB       int
	Accept      string
}

func (h *Handler) renderForm(w http.ResponseWriter, r *http.Request, status int, form map[string]string, rows []ItemRow, errs map[string]string) {
	ctx := r.Context()
	depts, err := h.Service.Departments(ctx, 0)
	if err != nil {
		h.Renderer.ServerError(w, r, err)
		return
	}
	if len(rows) == 0 {
		_, rows, _ = ParseItems(nil, nil, nil)
	}
	d := formData{Departments: depts, Form: form, Rows: rows, MaxMB: MaxFileBytes >> 20, Accept: Accept}
	if id, _ := strconv.ParseInt(form["ticket_id"], 10, 64); id > 0 {
		src, _, err := h.Service.FromTicket(ctx, id)
		if err != nil && !errors.Is(err, ErrNotFound) {
			h.Renderer.ServerError(w, r, err)
			return
		}
		if err == nil {
			d.Source = &src
		}
	}
	h.Renderer.Render(w, r, status, "kajian/form", web.Page{Title: "Input kajian", Nav: "kajian", Errors: errs, Data: d})
}

// newForm: ?tiket=ID mengisi form dari tiket permintaan.
func (h *Handler) newForm(w http.ResponseWriter, r *http.Request) {
	form := map[string]string{"kind": r.URL.Query().Get("kind")}
	if id, _ := strconv.ParseInt(r.URL.Query().Get("tiket"), 10, 64); id > 0 {
		_, f, err := h.Service.FromTicket(r.Context(), id)
		switch {
		case errors.Is(err, ErrNotFound):
			h.Renderer.Error(w, r, http.StatusNotFound, "Tiket tidak ditemukan.")
			return
		case err != nil:
			h.Renderer.ServerError(w, r, err)
			return
		}
		form = f
	}
	h.renderForm(w, r, http.StatusOK, form, nil, nil)
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	d, form, errs := ParseDraft(r.PostFormValue)
	items, rows, itemErr := ParseItems(r.PostForm["item_name"], r.PostForm["item_qty"], r.PostForm["item_unit"])
	d.Items = items
	if itemErr != "" {
		errs["items"] = itemErr
	} else if len(items) == 0 {
		errs["items"] = "Isi minimal satu barang yang diminta."
	}
	_, fh, err := r.FormFile("document")
	if err != nil && !errors.Is(err, http.ErrMissingFile) {
		h.Renderer.ServerError(w, r, err)
		return
	}
	file, fileErr, err := ReadFile(fh)
	if err != nil {
		h.Renderer.ServerError(w, r, err)
		return
	}
	if fileErr != "" {
		errs["document"] = fileErr
	}
	if len(errs) > 0 {
		h.renderForm(w, r, http.StatusUnprocessableEntity, form, rows, errs)
		return
	}
	id, fieldErrs, err := h.Service.Create(r.Context(), reqctx.UserFrom(r.Context()), d, file)
	if err != nil {
		h.Renderer.ServerError(w, r, err)
		return
	}
	if len(fieldErrs) > 0 {
		h.renderForm(w, r, http.StatusUnprocessableEntity, form, rows, fieldErrs)
		return
	}
	h.Renderer.Redirect(w, r, "/app/kajian/"+strconv.FormatInt(id, 10), "success", "Kajian tersimpan sebagai arsip.")
}

func (h *Handler) load(w http.ResponseWriter, r *http.Request) (Proposal, bool) {
	id, ok := web.IDParam(r, "id")
	if !ok {
		h.Renderer.Error(w, r, http.StatusNotFound, "")
		return Proposal{}, false
	}
	p, err := h.Service.Get(r.Context(), id)
	if errors.Is(err, ErrNotFound) {
		h.Renderer.Error(w, r, http.StatusNotFound, "Kajian tidak ditemukan.")
		return p, false
	}
	if err != nil {
		h.Renderer.ServerError(w, r, err)
		return p, false
	}
	return p, true
}

func (h *Handler) detail(w http.ResponseWriter, r *http.Request) {
	p, ok := h.load(w, r)
	if !ok {
		return
	}
	h.renderDetail(w, r, http.StatusOK, p, nil, nil)
}

// renderDetail menampilkan detail kajian. form & errs: isian form realisasi/tambah barang yang ditolak.
func (h *Handler) renderDetail(w http.ResponseWriter, r *http.Request, status int, p Proposal, form, errs map[string]string) {
	ctx := r.Context()
	today := h.Service.clock.Now().In(clock.Location).Format("2006-01-02")
	if form == nil {
		form = map[string]string{}
	}
	for k, v := range map[string]string{"qty": "1", "happened_on": today, "item_qty": "1"} {
		if form[k] == "" {
			form[k] = v
		}
	}
	d := detailData{P: p, Today: today, Form: form}
	var err error
	if d.Departments, err = h.Service.Departments(ctx, p.DepartmentID.Int64); err != nil {
		h.Renderer.ServerError(w, r, err)
		return
	}
	if d.Items, err = h.Service.Items(ctx, p.ID); err != nil {
		h.Renderer.ServerError(w, r, err)
		return
	}
	if d.Logs, err = h.Service.Logs(ctx, p.ID); err != nil {
		h.Renderer.ServerError(w, r, err)
		return
	}
	for _, it := range d.Items {
		d.CanReceive = d.CanReceive || it.Waiting() > 0
		d.CanDistribute = d.CanDistribute || it.Held() > 0
	}
	if d.Form["kind"] == "" || (d.Form["kind"] == LogReceived && !d.CanReceive) || (d.Form["kind"] == LogDistributed && !d.CanDistribute) {
		d.Form["kind"] = LogReceived
		if !d.CanReceive {
			d.Form["kind"] = LogDistributed
		}
	}
	h.Renderer.Render(w, r, status, "kajian/detail", web.Page{Title: p.No(), Nav: "kajian", Errors: errs, Data: d})
}

type detailData struct {
	P             Proposal
	Items         []Item
	Logs          []Log
	Today         string
	Form          map[string]string
	CanReceive    bool // masih ada barang yang belum datang
	CanDistribute bool // ada barang datang yang belum diserahkan
	Departments   []Option
}

// setUnit mengisi atau mengubah unit pengusul kajian.
func (h *Handler) setUnit(w http.ResponseWriter, r *http.Request) {
	id, ok := web.IDParam(r, "id")
	if !ok {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	raw := strings.TrimSpace(r.PostFormValue("department_id"))
	dept, perr := strconv.ParseInt(raw, 10, 64)
	if raw == "" {
		dept, perr = 0, nil
	}
	msg := "Pilih unit dari daftar."
	var err error
	if perr == nil && dept >= 0 {
		msg, err = h.Service.SetDepartment(ctx, reqctx.UserFrom(ctx), id, dept)
	}
	url := "/app/kajian/" + strconv.FormatInt(id, 10)
	switch {
	case errors.Is(err, ErrNotFound):
		h.Renderer.Error(w, r, http.StatusNotFound, "Data tidak ditemukan.")
	case err != nil:
		h.Renderer.ServerError(w, r, err)
	case msg != "":
		p, gerr := h.Service.Get(ctx, id)
		if gerr != nil {
			h.Renderer.ServerError(w, r, gerr)
			return
		}
		h.renderDetail(w, r, http.StatusUnprocessableEntity, p, map[string]string{"department_id": raw, "unit_open": "1"}, map[string]string{"department_id": msg})
	default:
		h.Renderer.Redirect(w, r, url, "success", "Unit pengusul disimpan.")
	}
}

// setLink mengisi, mengubah, atau menghapus tautan kajian.
func (h *Handler) setLink(w http.ResponseWriter, r *http.Request) {
	id, ok := web.IDParam(r, "id")
	if !ok {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	raw := r.PostFormValue("link")
	msg, err := h.Service.SetLink(ctx, reqctx.UserFrom(ctx), id, raw)
	switch {
	case errors.Is(err, ErrNotFound):
		h.Renderer.Error(w, r, http.StatusNotFound, "Data tidak ditemukan.")
	case err != nil:
		h.Renderer.ServerError(w, r, err)
	case msg != "":
		p, gerr := h.Service.Get(ctx, id)
		if gerr != nil {
			h.Renderer.ServerError(w, r, gerr)
			return
		}
		h.renderDetail(w, r, http.StatusUnprocessableEntity, p, map[string]string{"link": raw, "link_open": "1"}, map[string]string{"link": msg})
	default:
		h.Renderer.Redirect(w, r, "/app/kajian/"+strconv.FormatInt(id, 10), "success", "Tautan kajian disimpan.")
	}
}

// done mengarahkan kembali ke detail kajian dengan pesan sukses, atau pesan error bila msg terisi.
func (h *Handler) done(w http.ResponseWriter, r *http.Request, id int64, err error, msg, ok string) {
	url := "/app/kajian/" + strconv.FormatInt(id, 10)
	switch {
	case errors.Is(err, ErrNotFound):
		h.Renderer.Error(w, r, http.StatusNotFound, "Data tidak ditemukan.")
	case err != nil:
		h.Renderer.ServerError(w, r, err)
	case msg != "":
		h.Renderer.Redirect(w, r, url+"#realisasi", "error", msg)
	default:
		h.Renderer.Redirect(w, r, url+"#realisasi", "success", ok)
	}
}

func (h *Handler) addItem(w http.ResponseWriter, r *http.Request) {
	id, ok := web.IDParam(r, "id")
	if !ok {
		h.Renderer.Error(w, r, http.StatusNotFound, "")
		return
	}
	row := ItemRow{Name: strings.TrimSpace(r.PostFormValue("item_name")), Qty: strings.TrimSpace(r.PostFormValue("item_qty")),
		Unit: strings.TrimSpace(r.PostFormValue("item_unit"))}
	msg, err := h.Service.AddItem(r.Context(), reqctx.UserFrom(r.Context()), id, row)
	if err == nil && msg != "" {
		h.reject(w, r, id, map[string]string{"item_name": row.Name, "item_qty": row.Qty, "item_unit": row.Unit}, map[string]string{"item": msg})
		return
	}
	h.done(w, r, id, err, "", "Barang ditambahkan ke rincian kajian.")
}

func (h *Handler) deleteItem(w http.ResponseWriter, r *http.Request) {
	id, ok1 := web.IDParam(r, "id")
	item, ok2 := web.IDParam(r, "item")
	if !ok1 || !ok2 {
		h.Renderer.Error(w, r, http.StatusNotFound, "")
		return
	}
	msg, err := h.Service.DeleteItem(r.Context(), reqctx.UserFrom(r.Context()), id, item)
	h.done(w, r, id, err, msg, "Barang dihapus dari rincian kajian.")
}

func (h *Handler) record(w http.ResponseWriter, r *http.Request) {
	id, ok := web.IDParam(r, "id")
	if !ok {
		h.Renderer.Error(w, r, http.StatusNotFound, "")
		return
	}
	d, errs := ParseLog(r.PostFormValue, h.Service.clock.Now())
	var err error
	if len(errs) == 0 {
		var msg string
		if msg, err = h.Service.Record(r.Context(), reqctx.UserFrom(r.Context()), id, d); msg != "" {
			errs["qty"] = msg
		}
	}
	if err == nil && len(errs) > 0 {
		form := map[string]string{}
		for _, k := range []string{"kind", "item_id", "qty", "happened_on", "note"} {
			form[k] = strings.TrimSpace(r.PostFormValue(k))
		}
		h.reject(w, r, id, form, errs)
		return
	}
	okMsg := "Barang datang tercatat."
	if d.Kind == LogDistributed {
		okMsg = "Penyerahan barang tercatat."
	}
	h.done(w, r, id, err, "", okMsg)
}

// reject menampilkan ulang detail kajian dengan pesan di bawah isian yang ditolak (isian tetap).
func (h *Handler) reject(w http.ResponseWriter, r *http.Request, id int64, form, errs map[string]string) {
	p, err := h.Service.Get(r.Context(), id)
	switch {
	case errors.Is(err, ErrNotFound):
		h.Renderer.Error(w, r, http.StatusNotFound, "Kajian tidak ditemukan.")
	case err != nil:
		h.Renderer.ServerError(w, r, err)
	default:
		h.renderDetail(w, r, http.StatusUnprocessableEntity, p, form, errs)
	}
}

func (h *Handler) cancelLog(w http.ResponseWriter, r *http.Request) {
	id, ok1 := web.IDParam(r, "id")
	logID, ok2 := web.IDParam(r, "log")
	if !ok1 || !ok2 {
		h.Renderer.Error(w, r, http.StatusNotFound, "")
		return
	}
	msg, err := h.Service.CancelLog(r.Context(), reqctx.UserFrom(r.Context()), id, logID)
	h.done(w, r, id, err, msg, "Catatan realisasi dibatalkan.")
}

func (h *Handler) download(w http.ResponseWriter, r *http.Request) {
	p, ok := h.load(w, r)
	if !ok {
		return
	}
	f, err := h.Service.Store().Open(p.FileKey)
	if errors.Is(err, os.ErrNotExist) {
		h.Renderer.Error(w, r, http.StatusNotFound, "File dokumen kajian tidak ditemukan di penyimpanan.")
		return
	}
	if err != nil {
		h.Renderer.ServerError(w, r, err)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		h.Renderer.ServerError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", p.FileMime)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": p.FileName}))
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, "", st.ModTime().Truncate(time.Second), f)
}
