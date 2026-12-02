package integration

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"sikat/internal/audit"
	"sikat/internal/database"
	"sikat/internal/simrs"
)

// SourceSimrs adalah label sumber untuk data dari SIMRS (kolom source & pemetaan).
const SourceSimrs = "SIMRS"

// SimrsRoomSource adalah sumber daftar ruangan SIMRS (simrs.RuangAPI, atau tiruan di tes).
type SimrsRoomSource interface {
	Rooms(ctx context.Context) ([]simrs.Ruang, error)
}

// SimrsAPI adalah provider SIMRS lewat REST API. Saat ini hanya ruangan
// (sysadmin/get-ruang); unit tetap dikelola di SIKAT.
type SimrsAPI struct {
	Ruang SimrsRoomSource
}

// Kind mengembalikan ProviderSimrsAPI.
func (SimrsAPI) Kind() string { return ProviderSimrsAPI }

// Source mengembalikan SourceSimrs.
func (SimrsAPI) Source() string { return SourceSimrs }

// Rooms memetakan ruangan SIMRS ke Room. DepartmentRef = nomor departemen SIMRS
// (objectdepartemenfk), dipetakan ke unit SIKAT lewat simrs_department_units.
func (p SimrsAPI) Rooms(ctx context.Context) ([]Room, error) {
	list, err := p.Ruang.Rooms(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Room, 0, len(list))
	for i, r := range list {
		id := strconv.FormatInt(r.ID, 10)
		out = append(out, Room{Row: i + 1, ExternalID: id, Code: "SIMRS-" + id, Name: r.Nama,
			DepartmentRef: strconv.FormatInt(r.DepartemenID, 10), Active: true})
	}
	return out, nil
}

// ProviderOf mengembalikan provider sumber data entitas (LOCAL bila belum diatur).
func (s *Service) ProviderOf(ctx context.Context, entity string) string {
	var p string
	if err := s.db.QueryRowContext(ctx, `SELECT provider FROM integration_configs WHERE entity_type = ?`, entity).Scan(&p); err != nil {
		return ProviderLocal
	}
	return p
}

// RoomsFromSimrs: master ruangan bersumber API SIMRS dan adapternya terpasang.
func (s *Service) RoomsFromSimrs(ctx context.Context) bool {
	return s.ProviderAvailable(ProviderSimrsAPI) && s.ProviderOf(ctx, EntityRoom) == ProviderSimrsAPI
}

// SimrsDepartment adalah satu departemen SIMRS di halaman pemetaan.
type SimrsDepartment struct {
	ID       int64
	Rooms    []string // nama ruangan di departemen ini (urut nama)
	UnitID   int64    // unit SIKAT tujuan (0 = belum dipetakan)
	Imported int      // ruangan departemen ini yang sudah ada di SIKAT
}

// Mapped bernilai true bila departemen sudah dipetakan ke unit.
func (d SimrsDepartment) Mapped() bool { return d.UnitID != 0 }

// SimrsDepartments mengambil ruangan dari SIMRS dan mengelompokkannya per nomor
// departemen beserta unit SIKAT pemetaannya.
func (s *Service) SimrsDepartments(ctx context.Context, src SimrsRoomSource) ([]SimrsDepartment, error) {
	rooms, err := src.Rooms(ctx)
	if err != nil {
		return nil, err
	}
	units, err := s.departmentMap(ctx)
	if err != nil {
		return nil, err
	}
	imported := map[int64]int{}
	rows, err := s.db.QueryContext(ctx, `SELECT external_id FROM external_id_mappings WHERE source = ? AND entity_type = 'ROOM' AND missing_since IS NULL`, SourceSimrs)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for rows.Next() {
		var ext string
		if err := rows.Scan(&ext); err != nil {
			rows.Close()
			return nil, err
		}
		have[ext] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	byDept := map[int64]*SimrsDepartment{}
	for _, r := range rooms {
		d := byDept[r.DepartemenID]
		if d == nil {
			d = &SimrsDepartment{ID: r.DepartemenID, UnitID: units[r.DepartemenID]}
			byDept[r.DepartemenID] = d
		}
		d.Rooms = append(d.Rooms, r.Nama)
		if have[strconv.FormatInt(r.ID, 10)] {
			imported[r.DepartemenID]++
		}
	}
	out := make([]SimrsDepartment, 0, len(byDept))
	for id, d := range byDept {
		d.Imported = imported[id]
		sort.Slice(d.Rooms, func(i, j int) bool { return strings.ToLower(d.Rooms[i]) < strings.ToLower(d.Rooms[j]) })
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (s *Service) departmentMap(ctx context.Context) (map[int64]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT simrs_department_id, department_id FROM simrs_department_units`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[int64]int64{}
	for rows.Next() {
		var k, v int64
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		m[k] = v
	}
	return m, rows.Err()
}

// DepartmentChoice adalah pilihan admin untuk satu departemen SIMRS: unit yang ada
// (UnitID), unit baru (NewUnit), atau tidak dipetakan (keduanya kosong).
type DepartmentChoice struct {
	UnitID  int64
	NewUnit string
}

// ErrUnknownUnit: unit yang dipilih tidak ada atau nonaktif.
var ErrUnknownUnit = errors.New("unit tidak ditemukan atau nonaktif")

// SaveDepartmentMap menyimpan pemetaan departemen SIMRS → unit SIKAT. Unit baru dibuat
// dengan kode otomatis (unit bernama sama dipakai ulang). Departemen tanpa pilihan
// dilepas pemetaannya; ruangannya dinonaktifkan pada sinkron berikutnya.
func (s *Service) SaveDepartmentMap(ctx context.Context, by int64, choices map[int64]DepartmentChoice) (map[int64]string, error) {
	errs := map[int64]string{}
	for id, c := range choices {
		c.NewUnit = strings.Join(strings.Fields(c.NewUnit), " ")
		choices[id] = c
		if utf8.RuneCountInString(c.NewUnit) > 150 {
			errs[id] = "Nama unit maksimal 150 karakter."
		}
	}
	if len(errs) > 0 {
		return errs, nil
	}
	now := s.clock.Now()
	err := database.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		created := map[string]int64{}
		after := map[string]any{}
		for id, c := range choices {
			unit := c.UnitID
			if c.NewUnit != "" {
				key := strings.ToLower(c.NewUnit)
				if u, ok := created[key]; ok {
					unit = u
				} else {
					err := tx.QueryRowContext(ctx, `SELECT id FROM departments WHERE name = ?`, c.NewUnit).Scan(&unit)
					if errors.Is(err, sql.ErrNoRows) {
						code, err := database.NextCode(ctx, tx, "departments", "code", "UNT", 0, 3)
						if err != nil {
							return err
						}
						res, err := tx.ExecContext(ctx, `INSERT INTO departments (code, name, created_at, updated_at) VALUES (?, ?, ?, ?)`, code, c.NewUnit, now, now)
						if err != nil {
							return err
						}
						unit, _ = res.LastInsertId()
						if err := audit.Record(ctx, tx, now, audit.Entry{Action: "master.departments.create", EntityType: "departments", EntityID: unit,
							ActorUserID: by, After: map[string]any{"code": code, "name": c.NewUnit, "via": "pemetaan departemen SIMRS"}}); err != nil {
							return err
						}
					} else if err != nil {
						return err
					} else if _, err := tx.ExecContext(ctx, `UPDATE departments SET is_active = TRUE, updated_at = ? WHERE id = ? AND is_active = FALSE`, now, unit); err != nil {
						return err
					}
					created[key] = unit
				}
			} else if unit != 0 {
				var ok bool
				if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM departments WHERE id = ? AND is_active = TRUE)`, unit).Scan(&ok); err != nil {
					return err
				}
				if !ok {
					errs[id] = ErrUnknownUnit.Error()
					continue
				}
			}
			if unit == 0 {
				if _, err := tx.ExecContext(ctx, `DELETE FROM simrs_department_units WHERE simrs_department_id = ?`, id); err != nil {
					return err
				}
				continue
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO simrs_department_units (simrs_department_id, department_id, updated_by, updated_at) VALUES (?, ?, ?, ?)
				ON DUPLICATE KEY UPDATE updated_by = IF(department_id = VALUES(department_id), updated_by, VALUES(updated_by)),
				  updated_at = IF(department_id = VALUES(department_id), updated_at, VALUES(updated_at)), department_id = VALUES(department_id)`,
				id, unit, by, now); err != nil {
				return err
			}
			after[strconv.FormatInt(id, 10)] = unit
		}
		if len(errs) > 0 {
			return errRollback
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "integration.simrs_department_map", EntityType: "simrs_department_units",
			ActorUserID: by, After: after})
	})
	if errors.Is(err, errRollback) {
		return errs, nil
	}
	return nil, err
}

var errRollback = errors.New("rollback")

// resolveSimrsDepartment mencari unit SIKAT untuk nomor departemen SIMRS.
func resolveSimrsDepartment(ctx context.Context, tx *sql.Tx, ref string) (int64, bool, error) {
	n, err := strconv.ParseInt(ref, 10, 64)
	if err != nil || n <= 0 {
		return 0, false, nil
	}
	var id int64
	err = tx.QueryRowContext(ctx, `SELECT m.department_id FROM simrs_department_units m JOIN departments d ON d.id = m.department_id
		WHERE m.simrs_department_id = ? AND d.is_active = TRUE`, n).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return id, err == nil, err
}
