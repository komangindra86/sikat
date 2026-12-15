// Package tickets menangani pengajuan tiket (publik via QR & oleh petugas),
// penomoran, prioritas otomatis, antrean, klaim tiket, dan halaman pemantauan pelapor.
package tickets

import (
	"database/sql"
	"encoding/json"
	"sikat/internal/attachments"
	"sikat/internal/sla"
	"strconv"
	"strings"
	"time"
)

// Status tiket.
const (
	StatusNew        = "NEW"
	StatusClaimed    = "CLAIMED"
	StatusInProgress = "IN_PROGRESS"
	StatusPending    = "PENDING"
	StatusResolved   = "RESOLVED"
	StatusClosed     = "CLOSED"
	StatusCancelled  = "CANCELLED"
)

// Sumber tiket.
const (
	ChannelQR      = "QR"
	ChannelPhone   = "PHONE"
	ChannelMessage = "MESSAGE"
	ChannelWalkIn  = "WALK_IN"
)

// Jenis kejadian histori.
const (
	EventCreated = "CREATED"
	EventClaimed = "CLAIMED"
)

// Ticket adalah tiket beserta label relasinya.
type Ticket struct {
	ID               int64
	TicketNo         string
	Channel          string
	Status           string
	Priority         string
	PrioritySource   string
	PriorityRuleName sql.NullString
	DepartmentID     sql.NullInt64
	DepartmentName   sql.NullString
	RoomID           sql.NullInt64
	RoomName         sql.NullString
	RoomLocation     sql.NullString
	AssetID          sql.NullInt64
	AssetCode        sql.NullString
	AssetName        sql.NullString
	ReporterName     string
	ReporterPhone    sql.NullString
	ReporterDeptName sql.NullString
	CategoryName     string
	ITCategoryName   string
	TicketCategoryID int64
	ITCategoryID     int64
	// IsTriage: bidang tiket adalah Triase (perlu dipilah ke jenis/bidang yang tepat).
	IsTriage bool
	// ReportedCategoryName: jenis pilihan pelapor bila sudah dikoreksi.
	ReportedCategoryName sql.NullString
	// ProposalKind terisi (DEVICE/SYSTEM) = tiket permintaan perangkat/sistem baru;
	// Kepala Instalasi dapat membuat kajian dari tiket ini.
	ProposalKind      sql.NullString
	Description       string
	Impact            int
	Scope             int
	Replacement       string
	CriticalService   bool
	IncidentStartedAt sql.NullTime
	AssigneeID        sql.NullInt64
	AssigneeName      sql.NullString
	CreatedByID       sql.NullInt64 // petugas yang mencatat tiket (kosong = pelapor publik)
	CreatedByName     sql.NullString
	FirstResponseAt   sql.NullTime
	CreatedAt         time.Time
	AttachmentCount   int
	WorkStartedAt     sql.NullTime
	PendingSince      sql.NullTime
	PendingReason     sql.NullString
	ResolvedAt        sql.NullTime
	ClosedAt          sql.NullTime
	ServiceRestoredAt sql.NullTime
	ResolutionAction  sql.NullString
	ResolutionResult  sql.NullString
	ResolutionNote    sql.NullString
	ReporterFeedback  sql.NullString
	CancelReason      sql.NullString
	SLACycle          int
	// SLA diisi service untuk tampilan petugas (nil bila tiket tanpa kebijakan SLA).
	SLA *sla.TicketRow
}

// AssigneeFirstName untuk halaman pelapor (tanpa nama lengkap petugas).
func (t Ticket) AssigneeFirstName() string {
	n := t.AssigneeName.String
	for i, r := range n {
		if r == ' ' {
			return n[:i]
		}
	}
	return n
}

// Location menggabungkan unit dan ruangan untuk tampilan.
func (t Ticket) Location() string {
	switch {
	case t.DepartmentName.Valid && t.RoomName.Valid:
		return t.DepartmentName.String + " · " + t.RoomName.String
	case t.DepartmentName.Valid:
		return t.DepartmentName.String
	case t.RoomName.Valid:
		return t.RoomName.String
	}
	return "–"
}

// History adalah satu kejadian pada tiket.
type History struct {
	ID         int64
	EventType  string
	FromStatus sql.NullString
	ToStatus   sql.NullString
	FromPrio   sql.NullString
	ToPrio     sql.NullString
	Meta       sql.NullString
	ActorType  string
	ActorName  sql.NullString
	Note       sql.NullString
	CreatedAt  time.Time
}

// MetaValue membaca satu nilai teks dari kolom meta (JSON).
func (h History) MetaValue(key string) string {
	if !h.Meta.Valid {
		return ""
	}
	var m map[string]any
	if json.Unmarshal([]byte(h.Meta.String), &m) != nil {
		return ""
	}
	switch v := m[key].(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		if v {
			return "ya"
		}
		return "tidak"
	}
	return ""
}

// ActorFirstName untuk tampilan pelapor.
func (h History) ActorFirstName() string {
	n := h.ActorName.String
	for i, r := range n {
		if r == ' ' {
			return n[:i]
		}
	}
	return n
}

// Attachment adalah metadata lampiran.
type Attachment struct {
	ID           int64
	Width        sql.NullInt64
	Height       sql.NullInt64
	SizeBytes    int64
	UploadedBy   string
	Mime         string
	OriginalName sql.NullString
	CreatedAt    time.Time
}

// IsPDF: lampiran berupa dokumen PDF (bukan foto).
func (a Attachment) IsPDF() bool { return a.Mime == attachments.MimePDF }

// Draft adalah data pengajuan yang sudah diparse dari form.
type Draft struct {
	Channel              string
	CreatedBy            int64 // 0 = pelapor publik
	QRCodeID             int64
	DepartmentID         int64
	RoomID               int64
	AssetID              int64
	ReporterName         string
	ReporterPhone        string
	ReporterDepartmentID int64
	TicketCategoryID     int64
	Description          string
	Impact               int
	Scope                int
	Replacement          string
	IncidentStartedAt    *time.Time
	// RoomFromQR: ruangan berasal dari QR ruangan; perangkat yang dipilih wajib di ruangan itu.
	RoomFromQR bool
}

// Created adalah hasil pembuatan tiket. Token hanya tersedia saat ini (yang
// disimpan di database hanya hash-nya).
type Created struct {
	ID       int64
	Number   string
	Token    string
	Priority string
}

// ClaimResult adalah hasil percobaan mengambil tiket.
type ClaimResult struct {
	OK        bool
	Status    string
	ClaimedBy string
	ClaimedAt sql.NullTime
}

// QueueFilter untuk daftar tiket petugas.
type QueueFilter struct {
	Mode           string // available | mine | active
	UserID         int64
	OnlyCompetency bool
	// OnlyCoordinated: hanya bidang yang dikoordinasi pengguna (koordinator per bidang).
	OnlyCoordinated bool
	// ITCategoryID: hanya satu bidang (mis. tiket triase dari tautan dashboard).
	ITCategoryID int64
	Priority     string
	DepartmentID int64
	// Stage (mode mine): "" semua, StageActive belum selesai, StageDone sudah selesai/berakhir.
	Stage         string
	Limit, Offset int
}

// Tahap tiket di "Tiket saya".
const (
	StageActive = "aktif"
	StageDone   = "selesai"
)

// MineCounts adalah jumlah tiket yang diambil pengguna, per tahap.
type MineCounts struct {
	Active, Done int
}

// All adalah jumlah seluruh tiket yang diambil.
func (m MineCounts) All() int { return m.Active + m.Done }

// Workload adalah beban kerja satu petugas.
type Workload struct {
	UserID  int64
	Name    string
	Role    string
	Primary int
	Support int
}

// Category adalah pilihan jenis gangguan.
type Category struct {
	ID             int64
	Name           string
	HelpText       sql.NullString
	ITCategoryID   int64
	ITCategoryName string
	IsTriage       bool
	// ITCategoryHelp: penjelasan bidang dengan bahasa awam untuk pelapor.
	ITCategoryHelp sql.NullString
	// ProposalKind terisi (DEVICE/SYSTEM) = permintaan perangkat/sistem baru: Kepala
	// Instalasi diberi tahu dan dapat membuat kajian dari tiketnya.
	ProposalKind sql.NullString
	// Ask: pertanyaan form yang berkaitan dengan jenis ini.
	Ask Ask
}

// Ask menandai pertanyaan form lapor yang ditanyakan untuk satu jenis gangguan.
// Pertanyaan yang tidak ditanyakan disembunyikan di form dan nilainya diabaikan server.
type Ask struct {
	Impact      bool // dampak pelayanan & siapa yang terdampak (false = permintaan layanan)
	Replacement bool // perangkat pengganti
	Since       bool // sejak kapan
	Asset       bool // perangkat yang bermasalah
	Photo       bool // foto
}

// AskAll menanyakan semua pertanyaan (jenis tidak dikenal / belum dipilih).
var AskAll = Ask{Impact: true, Replacement: true, Since: true, Asset: true, Photo: true}

// Fields adalah daftar kode pertanyaan untuk atribut data-ask di form ("impact since ...").
func (a Ask) Fields() string {
	var out []string
	for _, f := range []struct {
		on   bool
		code string
	}{{a.Impact, "impact"}, {a.Replacement, "replacement"}, {a.Since, "since"}, {a.Asset, "asset"}, {a.Photo, "photo"}} {
		if f.on {
			out = append(out, f.code)
		}
	}
	return strings.Join(out, " ")
}

// Option adalah pilihan select umum.
type Option struct {
	ID    int64
	Label string
}

// Summary adalah angka ringkasan tiket untuk beranda.
type Summary struct {
	ByStatus       map[string]int
	CriticalNew    int
	MineActive     int
	AvailableForMe int
	CreatedToday   int
}
