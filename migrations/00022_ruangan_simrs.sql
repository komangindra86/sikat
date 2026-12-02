-- Master ruangan diambil dari API SIMRS (sysadmin/get-ruang). API hanya memberi
-- nomor departemen (objectdepartemenfk) tanpa namanya, sehingga Admin memetakan
-- setiap departemen SIMRS ke unit SIKAT secara manual (Integrasi › Ruangan SIMRS).
-- Beberapa departemen boleh dipetakan ke unit yang sama. Ruangan dari departemen
-- yang belum dipetakan tidak diambil.
--   Sinkron ruangan: provider SIMRS_API, tiap 60 menit, data SIMRS diutamakan.
--   Ruangan yang tidak ada lagi di SIMRS dinonaktifkan (tidak dihapus).

-- +goose Up
CREATE TABLE simrs_department_units (
  simrs_department_id INT UNSIGNED    NOT NULL PRIMARY KEY COMMENT 'objectdepartemenfk di SIMRS',
  department_id       BIGINT UNSIGNED NOT NULL,
  updated_by          BIGINT UNSIGNED NULL,
  updated_at          DATETIME(3)     NOT NULL,
  KEY ix_sdu_department (department_id),
  CONSTRAINT fk_sdu_department FOREIGN KEY (department_id) REFERENCES departments (id),
  CONSTRAINT fk_sdu_user       FOREIGN KEY (updated_by)    REFERENCES users (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

UPDATE integration_configs
   SET provider = 'SIMRS_API', is_enabled = TRUE, schedule_minutes = 60, conflict_policy = 'PREFER_SOURCE',
       retry_count = 0, next_retry_at = NULL, updated_at = UTC_TIMESTAMP(3)
 WHERE entity_type = 'ROOM';

-- +goose Down
-- Ruangan yang sudah diambil dari SIMRS tetap ada (sumber SIMRS) dan kembali dikelola lokal.
UPDATE integration_configs
   SET provider = 'LOCAL', is_enabled = FALSE, schedule_minutes = NULL, conflict_policy = 'KEEP_LOCAL',
       retry_count = 0, next_retry_at = NULL, updated_at = UTC_TIMESTAMP(3)
 WHERE entity_type = 'ROOM';
DROP TABLE simrs_department_units;
