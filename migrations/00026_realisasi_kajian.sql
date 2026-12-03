-- Realisasi kajian: rincian barang yang diminta dan pencatatan barang datang serta
-- barang yang sudah diserahkan ke unit/user. Status realisasi dihitung dari jumlahnya:
--   PLANNED   Belum terealisasi   = belum ada barang yang datang (atau rincian belum diisi)
--   PARTIAL   Datang sebagian     = sebagian barang sudah datang
--   DELIVERED Menunggu distribusi = semua barang sudah datang, belum semuanya diserahkan
--   DONE      Selesai             = semua barang sudah diserahkan ke unit/user
-- Untuk kajian sistem/aplikasi, "barang" adalah modul/fitur: datang = selesai dibuat/
-- diterima dari vendor, diserahkan = sudah dipakai unit.

-- +goose Up
ALTER TABLE proposals
  ADD COLUMN realization ENUM('PLANNED','PARTIAL','DELIVERED','DONE') NOT NULL DEFAULT 'PLANNED'
      COMMENT 'dihitung aplikasi dari proposal_items' AFTER summary,
  ADD KEY ix_proposals_realization (realization, created_at);

CREATE TABLE proposal_items (
  id               BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  proposal_id      BIGINT UNSIGNED NOT NULL,
  name             VARCHAR(150) NOT NULL,
  qty              INT UNSIGNED NOT NULL COMMENT 'jumlah yang diminta',
  unit             VARCHAR(30)  NOT NULL,
  received_qty     INT UNSIGNED NOT NULL DEFAULT 0 COMMENT 'jumlah yang sudah datang (dari proposal_item_logs)',
  distributed_qty  INT UNSIGNED NOT NULL DEFAULT 0 COMMENT 'jumlah yang sudah diserahkan ke unit/user',
  created_at       DATETIME(3)  NOT NULL,
  updated_at       DATETIME(3)  NOT NULL,
  KEY ix_proposal_items_proposal (proposal_id),
  CONSTRAINT fk_proposal_items_proposal FOREIGN KEY (proposal_id) REFERENCES proposals (id),
  CONSTRAINT chk_proposal_items_qty CHECK (qty > 0 AND received_qty <= qty AND distributed_qty <= received_qty)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE proposal_item_logs (
  id           BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  item_id      BIGINT UNSIGNED NOT NULL,
  kind         ENUM('RECEIVED','DISTRIBUTED') NOT NULL COMMENT 'RECEIVED = barang datang, DISTRIBUTED = diserahkan ke unit/user',
  qty          INT UNSIGNED NOT NULL,
  happened_on  DATE         NOT NULL,
  note         VARCHAR(500) NULL COMMENT 'mis. no. BAST/faktur, atau unit & penerima barang',
  created_by   BIGINT UNSIGNED NOT NULL,
  created_at   DATETIME(3)  NOT NULL,
  KEY ix_proposal_item_logs_item (item_id, happened_on),
  CONSTRAINT fk_proposal_item_logs_item FOREIGN KEY (item_id)    REFERENCES proposal_items (id),
  CONSTRAINT fk_proposal_item_logs_user FOREIGN KEY (created_by) REFERENCES users (id),
  CONSTRAINT chk_proposal_item_logs_qty CHECK (qty > 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- +goose Down
DROP TABLE proposal_item_logs;
DROP TABLE proposal_items;
ALTER TABLE proposals DROP KEY ix_proposals_realization, DROP COLUMN realization;
