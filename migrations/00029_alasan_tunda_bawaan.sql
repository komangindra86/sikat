-- Menunda tiket wajib memilih alasan dari Master Data › Alasan Tunda (dijaga juga
-- oleh CHECK chk_tickets_pending). Bila semua alasan dinonaktifkan/dihapus, form
-- Tunda tampil tanpa pilihan dan tiket tidak dapat ditunda. Migrasi ini memulihkan
-- alasan bawaan hanya bila tidak ada satu pun alasan aktif:
--   1. alasan bawaan yang ada tetapi nonaktif diaktifkan kembali;
--   2. alasan bawaan yang tidak ada ditambahkan dengan kode ALS-NN berikutnya.
-- Sejak versi ini aplikasi menolak menonaktifkan/menghapus alasan aktif terakhir.
-- Down tidak mengubah data (alasan yang dipulihkan tetap ada).

-- +goose Up
SET @t = UTC_TIMESTAMP(3);
SET @kosong = (SELECT COUNT(*) = 0 FROM pending_reasons WHERE is_active = TRUE);

CREATE TEMPORARY TABLE alasan_bawaan (
  label         VARCHAR(120) NOT NULL PRIMARY KEY,
  requires_note BOOLEAN      NOT NULL,
  sort_order    INT          NOT NULL,
  n             INT          NOT NULL
);
INSERT INTO alasan_bawaan (label, requires_note, sort_order, n) VALUES
  ('Menunggu sparepart',         FALSE, 10, 1),
  ('Menunggu vendor',            FALSE, 20, 2),
  ('Menunggu pengguna/unit',     FALSE, 30, 3),
  ('Menunggu jadwal pengerjaan', FALSE, 40, 4),
  ('Lainnya',                    TRUE,  90, 5);

UPDATE pending_reasons p JOIN alasan_bawaan b ON b.label = p.label
   SET p.is_active = TRUE, p.updated_at = @t
 WHERE @kosong;

SET @maks = (SELECT GREATEST(
  COALESCE((SELECT current_value FROM number_sequences WHERE name = 'ALS' AND year = 0), 0),
  COALESCE((SELECT MAX(CAST(SUBSTRING_INDEX(code, '-', -1) AS UNSIGNED)) FROM pending_reasons WHERE REGEXP_LIKE(code, '^ALS-[0-9]+$', 'c')), 0)));

INSERT INTO pending_reasons (code, label, pauses_sla, requires_note, sort_order, is_active, created_at, updated_at)
SELECT CONCAT('ALS-', LPAD(CAST(@maks + ROW_NUMBER() OVER (ORDER BY b.n) AS UNSIGNED), 2, '0')), b.label, FALSE, b.requires_note, b.sort_order, TRUE, @t, @t
  FROM alasan_bawaan b
 WHERE @kosong AND NOT EXISTS (SELECT 1 FROM pending_reasons p WHERE p.label = b.label);

INSERT INTO number_sequences (name, year, current_value)
SELECT * FROM (
  SELECT 'ALS' AS name, 0 AS year, MAX(CAST(SUBSTRING_INDEX(code, '-', -1) AS UNSIGNED)) AS v
  FROM pending_reasons WHERE REGEXP_LIKE(code, '^ALS-[0-9]+$', 'c')
) s WHERE s.v IS NOT NULL
ON DUPLICATE KEY UPDATE current_value = GREATEST(current_value, s.v);

DROP TEMPORARY TABLE alasan_bawaan;

-- +goose Down
SELECT 1;
