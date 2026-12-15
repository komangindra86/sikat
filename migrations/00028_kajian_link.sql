-- Kajian boleh menyertakan satu tautan (mis. e-katalog, Google Drive, dokumen
-- pendukung daring). Opsional; dokumen kajian tetap wajib diunggah.

-- +goose Up
ALTER TABLE proposals ADD COLUMN link VARCHAR(500) NULL AFTER requester_name;

-- +goose Down
ALTER TABLE proposals DROP COLUMN link;
