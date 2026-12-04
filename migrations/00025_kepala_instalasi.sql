-- Struktur organisasi Instalasi IT: Kepala Instalasi, Koordinator, Petugas.
--   Role baru HEAD "Kepala Instalasi IT" dengan semua hak akses (matriks di kode):
--   memantau dan mengerjakan tiket, kegiatan, maintenance, laporan, SLA, perangkat,
--   mengelola sistem seperti Admin IT (akun, master data, pengaturan, backup), dan
--   satu-satunya yang menginput kajian.
--   Notifikasi bawaan Kepala: tiket baru berprioritas Tinggi atau permintaan perangkat/
--   sistem baru (TICKET_CREATED, disaring di aplikasi), tiket kritis, SLA terlewati, dan
--   tiket yang ditugaskan kepadanya.
--
-- Alur kajian direvisi: kajian diinput Kepala Instalasi (boleh dari tiket permintaan)
-- dan langsung tersimpan sebagai arsip. Form kajian publik, link pemantauan pemohon,
-- dan langkah "Terima kajian" dihapus. Jenis gangguan dengan proposal_kind kini
-- membuat tiket permintaan biasa dari form lapor; Kepala diberi tahu dan dapat
-- membuat kajian dari halaman tiket.

-- +goose Up
INSERT INTO roles (code, name, description, is_system, created_at, updated_at) VALUES
  ('HEAD', 'Kepala Instalasi IT', 'Semua hak akses: memantau dan mengerjakan seluruh pekerjaan IT, menginput kajian, dan mengelola sistem', TRUE, UTC_TIMESTAMP(3), UTC_TIMESTAMP(3));

INSERT INTO notification_preferences (role_id, event_type, channel, updated_at)
SELECT r.id, p.ev, p.ch, UTC_TIMESTAMP(3) FROM (
            SELECT 'TICKET_CREATED' ev, 'PUSH' ch
  UNION ALL SELECT 'TICKET_CRITICAL', 'PUSH'
  UNION ALL SELECT 'TICKET_CLAIMED', 'NONE'
  UNION ALL SELECT 'TICKET_STARTED', 'NONE'
  UNION ALL SELECT 'TICKET_PENDING', 'NONE'
  UNION ALL SELECT 'TICKET_RESOLVED', 'NONE'
  UNION ALL SELECT 'TICKET_REOPENED', 'NONE'
  UNION ALL SELECT 'TICKET_ASSIGNED', 'PUSH'
  UNION ALL SELECT 'TICKET_TRANSFERRED', 'NONE'
  UNION ALL SELECT 'SLA_WARNING', 'NONE'
  UNION ALL SELECT 'SLA_BREACH', 'PUSH'
  UNION ALL SELECT 'REPEAT_DAMAGE', 'INBOX'
  UNION ALL SELECT 'LICENSE_EXPIRY', 'INBOX'
) p JOIN roles r ON r.code = 'HEAD'
ON DUPLICATE KEY UPDATE event_type = event_type;

-- Kajian tidak lagi dikirim pemohon: event "Kajian baru masuk" tidak dipakai.
-- Notifikasi lama di inbox tetap ada (masih bisa dibuka).
DELETE FROM notification_preferences WHERE event_type = 'PROPOSAL_SUBMITTED';

ALTER TABLE proposals
  ADD COLUMN ticket_id  BIGINT UNSIGNED NULL COMMENT 'tiket permintaan asal kajian (opsional)' AFTER department_id,
  ADD COLUMN created_by BIGINT UNSIGNED NULL COMMENT 'Kepala Instalasi yang menginput; NULL = data lama' AFTER file_sha256;
-- Kajian lama (dari form publik) dicatat atas nama admin yang menerimanya.
UPDATE proposals SET created_by = received_by;
ALTER TABLE proposals
  DROP CHECK chk_proposals_received,
  DROP FOREIGN KEY fk_proposals_qr,
  DROP FOREIGN KEY fk_proposals_recv,
  DROP INDEX uq_proposals_token,
  DROP INDEX ix_proposals_status,
  DROP INDEX fk_proposals_qr,
  DROP INDEX fk_proposals_recv,
  DROP COLUMN public_token_hash,
  DROP COLUMN requester_phone,
  DROP COLUMN qr_code_id,
  DROP COLUMN status,
  DROP COLUMN received_by,
  DROP COLUMN received_at,
  DROP COLUMN received_note,
  MODIFY requester_name VARCHAR(120) NULL COMMENT 'pengusul (opsional)',
  ADD KEY ix_proposals_created (created_at),
  ADD CONSTRAINT fk_proposals_ticket  FOREIGN KEY (ticket_id)  REFERENCES tickets (id),
  ADD CONSTRAINT fk_proposals_creator FOREIGN KEY (created_by) REFERENCES users (id);

ALTER TABLE ticket_categories
  MODIFY proposal_kind ENUM('DEVICE','SYSTEM') NULL
      COMMENT 'terisi = permintaan perangkat/sistem baru: Kepala Instalasi diberi tahu dan dapat membuat kajian dari tiketnya';

-- +goose Down
ALTER TABLE ticket_categories
  MODIFY proposal_kind ENUM('DEVICE','SYSTEM') NULL
      COMMENT 'terisi = di form lapor publik diarahkan ke form kajian kebutuhan';

-- Kajian yang diinput Kepala dianggap sudah diterima (arsip). Token pemantauan tidak
-- bisa dipulihkan, sehingga kolomnya dibiarkan NULL-able.
ALTER TABLE proposals
  ADD COLUMN public_token_hash BINARY(32) NULL COMMENT 'SHA-256 token link pemantauan pemohon' AFTER id,
  ADD COLUMN requester_phone VARCHAR(30) NULL AFTER requester_name,
  ADD COLUMN qr_code_id BIGINT UNSIGNED NULL AFTER requester_phone,
  ADD COLUMN status ENUM('SUBMITTED','RECEIVED') NOT NULL DEFAULT 'SUBMITTED' AFTER file_sha256,
  ADD COLUMN received_by BIGINT UNSIGNED NULL AFTER status,
  ADD COLUMN received_at DATETIME(3) NULL AFTER received_by,
  ADD COLUMN received_note VARCHAR(1000) NULL AFTER received_at;
UPDATE proposals SET status = 'RECEIVED', received_by = created_by, received_at = created_at,
                     requester_name = COALESCE(requester_name, '');
ALTER TABLE proposals
  DROP FOREIGN KEY fk_proposals_ticket,
  DROP FOREIGN KEY fk_proposals_creator,
  DROP INDEX fk_proposals_ticket,
  DROP INDEX fk_proposals_creator,
  DROP INDEX ix_proposals_created,
  DROP COLUMN ticket_id,
  DROP COLUMN created_by,
  MODIFY requester_name VARCHAR(120) NOT NULL,
  ADD UNIQUE KEY uq_proposals_token (public_token_hash),
  ADD KEY ix_proposals_status (status, created_at),
  ADD CONSTRAINT fk_proposals_qr   FOREIGN KEY (qr_code_id)  REFERENCES qr_codes (id),
  ADD CONSTRAINT fk_proposals_recv FOREIGN KEY (received_by) REFERENCES users (id),
  ADD CONSTRAINT chk_proposals_received CHECK ((status = 'RECEIVED') = (received_at IS NOT NULL));

INSERT INTO notification_preferences (role_id, event_type, channel, updated_at)
SELECT r.id, 'PROPOSAL_SUBMITTED', p.ch, UTC_TIMESTAMP(3) FROM (
            SELECT 'ADMIN' role, 'PUSH' ch
  UNION ALL SELECT 'COORDINATOR', 'NONE'
  UNION ALL SELECT 'TECHNICIAN', 'NONE'
) p JOIN roles r ON r.code = p.role
ON DUPLICATE KEY UPDATE event_type = event_type;

-- Pengguna Kepala Instalasi dikembalikan menjadi Admin IT (hak kelola sistem tetap ada).
UPDATE users SET role_id = (SELECT id FROM (SELECT id FROM roles WHERE code = 'ADMIN') a), updated_at = UTC_TIMESTAMP(3)
 WHERE role_id = (SELECT id FROM (SELECT id FROM roles WHERE code = 'HEAD') h);
DELETE FROM notification_preferences WHERE role_id = (SELECT id FROM roles WHERE code = 'HEAD');
DELETE FROM roles WHERE code = 'HEAD';
