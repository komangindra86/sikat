-- Lampiran tiket dan kegiatan boleh berupa PDF selain foto (JPG/PNG/WebP).
-- Foto tetap di-encode ulang menjadi JPEG; PDF disimpan apa adanya (diperiksa dari
-- isi file, diawali "%PDF-") dengan batas ukuran unggah yang sama.
--
-- Down gagal bila sudah ada lampiran PDF; hapus/pindahkan lampiran PDF dulu bila perlu
-- kembali ke versi sebelumnya (data tidak dihapus otomatis).

-- +goose Up
ALTER TABLE attachments
  DROP CHECK chk_attachments_mime,
  ADD CONSTRAINT chk_attachments_mime CHECK (mime_type IN ('image/jpeg','image/png','image/webp','application/pdf'));

-- +goose Down
ALTER TABLE attachments
  DROP CHECK chk_attachments_mime,
  ADD CONSTRAINT chk_attachments_mime CHECK (mime_type IN ('image/jpeg','image/png','image/webp'));
