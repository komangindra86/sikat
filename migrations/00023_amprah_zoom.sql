-- Jenis gangguan baru di bidang Pelayanan & Support: "Amprah link Zoom meeting",
-- untuk unit yang meminta dibuatkan link Zoom rapat/kegiatan. Tampil di form lapor
-- (QR) setelah pelapor memilih Pelayanan & Support, sebelum "Lainnya".

-- +goose Up
INSERT INTO ticket_categories (it_category_id, name, help_text, default_priority, sort_order, created_at, updated_at)
SELECT c.id, 'Amprah link Zoom meeting',
       'Minta dibuatkan link Zoom untuk rapat atau kegiatan. Tulis tanggal, jam, dan nama kegiatannya.',
       'LOW', 80, UTC_TIMESTAMP(3), UTC_TIMESTAMP(3)
FROM it_categories c
WHERE c.name = 'Pelayanan & Support'
  AND NOT EXISTS (SELECT 1 FROM ticket_categories x WHERE x.name = 'Amprah link Zoom meeting');

-- +goose Down
-- Dihapus bila belum dirujuk data lain (tiket, aturan prioritas, SLA, template, riwayat);
-- bila sudah dipakai, hanya dinonaktifkan.
CREATE TEMPORARY TABLE tmp_zoom (id BIGINT UNSIGNED PRIMARY KEY, used BOOLEAN);
INSERT INTO tmp_zoom
SELECT x.id,
       EXISTS (SELECT 1 FROM tickets t WHERE t.ticket_category_id = x.id OR t.reported_ticket_category_id = x.id)
    OR EXISTS (SELECT 1 FROM priority_rules p WHERE p.ticket_category_id = x.id)
    OR EXISTS (SELECT 1 FROM sla_policies s WHERE s.ticket_category_id = x.id)
    OR EXISTS (SELECT 1 FROM action_templates a WHERE a.ticket_category_id = x.id)
    OR EXISTS (SELECT 1 FROM asset_maintenance_histories h WHERE h.ticket_category_id = x.id)
FROM ticket_categories x WHERE x.name = 'Amprah link Zoom meeting';
UPDATE ticket_categories x JOIN tmp_zoom z ON z.id = x.id AND z.used
   SET x.is_active = FALSE, x.updated_at = UTC_TIMESTAMP(3);
DELETE x FROM ticket_categories x JOIN tmp_zoom z ON z.id = x.id AND NOT z.used;
DROP TEMPORARY TABLE tmp_zoom;
