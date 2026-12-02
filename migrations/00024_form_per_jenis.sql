-- Form lapor menyesuaikan jenis masalah: pertanyaan yang tidak berkaitan disembunyikan
-- (mis. "Amprah link Zoom meeting" tidak menanyakan dampak pelayanan). Per jenis gangguan:
--   ask_impact      "Apakah pelayanan terganggu?" + "Siapa saja yang terdampak?"
--                   (tidak ditanya = permintaan layanan: dampak 0, terdampak 1)
--   ask_replacement "Ada perangkat lain yang bisa dipakai sementara?"
--   ask_since       "Sejak kapan?"
--   ask_asset       "Perangkat yang bermasalah" (form QR ruangan & Catat tiket)
--   ask_photo       Foto
-- Bawaan semuanya ditanyakan; jenis baru buatan admin juga menanyakan semuanya.

-- +goose Up
ALTER TABLE ticket_categories
  ADD COLUMN ask_impact      BOOLEAN NOT NULL DEFAULT TRUE AFTER proposal_kind,
  ADD COLUMN ask_replacement BOOLEAN NOT NULL DEFAULT TRUE AFTER ask_impact,
  ADD COLUMN ask_since       BOOLEAN NOT NULL DEFAULT TRUE AFTER ask_replacement,
  ADD COLUMN ask_asset       BOOLEAN NOT NULL DEFAULT TRUE AFTER ask_since,
  ADD COLUMN ask_photo       BOOLEAN NOT NULL DEFAULT TRUE AFTER ask_asset;

-- Pemetaan jenis bawaan: I = dampak & terdampak, R = perangkat pengganti, S = sejak kapan,
-- A = perangkat, F = foto. Jenis yang tidak tercantum tetap menanyakan semuanya.
CREATE TEMPORARY TABLE tmp_form_jenis (name VARCHAR(120) PRIMARY KEY, ask VARCHAR(5) NOT NULL);
INSERT INTO tmp_form_jenis VALUES
  -- Pelayanan & Support: gangguan perangkat menanyakan semuanya.
  ('Internet atau jaringan mati',            'ISAF'),
  ('Amprah link Zoom meeting',               ''),
  -- Administrasi & Inventaris
  ('Permintaan perangkat baru',              ''),
  ('Pemindahan atau serah terima perangkat', 'A'),
  ('Lainnya (Administrasi & Inventaris)',    'A'),
  -- Mutu
  ('Laporan kasus atau penyimpangan SIMRS',  'ISF'),
  ('Permintaan data indikator mutu SIMRS',   ''),
  ('Lainnya (Mutu)',                         ''),
  -- ERM
  ('SIMRS error atau tidak bisa dibuka',     'ISF'),
  ('Aplikasi lain bermasalah',               'ISF'),
  ('Lainnya (ERM)',                          'ISF'),
  -- System Developer
  ('Usulan sistem atau fitur baru',          ''),
  ('Penambahan atau perubahan form',         'F'),
  ('Perbaikan sistem',                       'ISF'),
  ('Lainnya (System Developer)',             'F'),
  -- Keamanan Sistem
  ('Lupa password atau akun terkunci',       'I'),
  ('Permintaan atau pencabutan hak akses',   ''),
  ('Lainnya (Keamanan Sistem)',              'ISF');
UPDATE ticket_categories x JOIN tmp_form_jenis m ON m.name = x.name
   SET x.ask_impact      = LOCATE('I', m.ask) > 0,
       x.ask_replacement = LOCATE('R', m.ask) > 0,
       x.ask_since       = LOCATE('S', m.ask) > 0,
       x.ask_asset       = LOCATE('A', m.ask) > 0,
       x.ask_photo       = LOCATE('F', m.ask) > 0,
       x.updated_at      = UTC_TIMESTAMP(3);
DROP TEMPORARY TABLE tmp_form_jenis;

-- +goose Down
ALTER TABLE ticket_categories
  DROP COLUMN ask_impact, DROP COLUMN ask_replacement, DROP COLUMN ask_since,
  DROP COLUMN ask_asset, DROP COLUMN ask_photo;
