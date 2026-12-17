# SIKAT — Panduan Admin IT

Admin IT mengelola akun, master data, konfigurasi, backup, dan keamanan. Admin
tidak menangani tiket (Q6); gunakan akun terpisah bila perlu ikut menangani.
Instalasi server: DEPLOYMENT.md.

## 1. Langkah awal (urutan disarankan)

1. **Pengaturan** → nama rumah sakit, kontak IT, batas login, upload, tutup
   otomatis, ambang kerusakan berulang, masa simpan foto.
2. **Master Data** (urutan): Unit → Ruangan → Bidang (tetapkan **koordinator** tiap
   bidang) → Jenis Gangguan → Kategori Perangkat → Perangkat (menu Daftar
   Perangkat). Kode (mis. `UNT-001`,
   `RNG-0001`, kode inventaris `PRK-2026-0001`) dibuat otomatis saat disimpan dan
   tidak dapat diubah; cukup isi nama dan data lainnya.
   Daftar pegawai tidak diisi di SIKAT: saran nama pelapor saat petugas mencatat
   tiket diambil dari API pegawai SIMRS (sama dengan aplikasi CSSD), diatur tim
   server lewat `SIKAT_SIMRS_*` di `.env`.
3. **Pengguna** → buat akun Kepala Instalasi, koordinator & petugas (password sementara, wajib
   diganti saat login pertama), centang **kompetensi** (bidang) petugas.
4. **QR Code** → *Buat semua QR ruangan* / QR perangkat → cetak → tempel.
   Pastikan alamat aplikasi (`SIKAT_BASE_URL`) sudah final sebelum mencetak.
   Untuk area umum (lobi, lift, grup WA), buat **QR global** → *Cetak poster*:
   pelapor memilih unit dan ruangan sendiri. Hanya satu QR global yang aktif;
   *Buat ulang* bila poster lama perlu diganti (misalnya disalahgunakan).
5. **Backup** → *Backup sekarang* lalu *Uji restore*; pastikan salinan off-site berjalan.

## 2. Pengguna & hak akses

| Role | Dapat |
|---|---|
| Kepala Instalasi IT | **Semua fitur**: beranda seluruh bidang, semua tiket (ambil, kerjakan, ambil alih, ubah prioritas, batal), kegiatan semua petugas (satu-satunya role yang melihat dan dapat menghapus kegiatan semua petugas), maintenance, laporan, SLA, perangkat, input **kajian kebutuhan**, dan semua hak Admin IT. Dapat diberi kompetensi bidang dan dipilih sebagai anggota tim tiket |
| Admin IT | Akun, master data, QR, konfigurasi (SLA, prioritas, notifikasi), backup, jejak audit, laporan semua |
| Koordinator IT | Semua tiket (fokus bidangnya), ambil alih/prioritas/batal/tutup/koreksi lokasi tiket bidangnya, SLA, perangkat sering rusak, laporan semua. Kegiatan: hanya yang ia buat atau ikuti |
| Petugas IT | Antrean dan **Tiket saya** (semua tiket yang pernah diambil, selesai maupun belum), koreksi lokasi tiket yang ditanganinya, kegiatan sendiri (hapus kegiatan yang dibuatnya), laporan pribadi |

- Harus tersisa minimal satu **Admin IT atau Kepala Instalasi IT** aktif. Pilihan role
  hanya menampilkan role yang dikenali aplikasi.
- **Reset password**: Pengguna → ubah → *Reset password*. Password sementara wajib
  diganti; semua session lama pengguna tersebut langsung berakhir.
- **Nonaktifkan** akun pegawai yang keluar (bukan dihapus) — session-nya berakhir
  otomatis dan histori tetap utuh.
- Akun terkunci karena gagal login terbuka otomatis setelah lama kunci (Pengaturan).

## 3. Konfigurasi tiket

| Menu | Isi |
|---|---|
| Master Data › Bidang | **Penjelasan untuk pelapor**: contoh masalah dengan bahasa sehari-hari, tampil di form lapor saat pelapor memilih bagian. |
| Master Data › Jenis Gangguan | Pilihan bahasa awam untuk pelapor + bidang + prioritas bawaan. Pelapor memilih bidang dulu, lalu jenis gangguannya. "Lainnya (bidang)" untuk masalah di luar daftar per bidang; "Lainnya" menuju bidang **Triase**. Centang pertanyaan yang berkaitan: dampak & yang terdampak, perangkat pengganti, sejak kapan, perangkat, foto. Pertanyaan yang tidak dicentang disembunyikan di form lapor dan Catat tiket; tanpa dampak = permintaan layanan (prioritas Rendah). |
| Master Data › Aturan Prioritas | Aturan berurutan (dampak, cakupan, perangkat pengganti, layanan kritis). Uji di *Uji aturan*. |
| Master Data › Alasan Tunda | Termasuk tanda "Menghentikan SLA". Minimal satu alasan harus tetap aktif (petugas wajib memilih alasan saat menunda tiket) |
| Master Data › Template Tindakan | Teks tindakan siap pakai petugas |
| Master Data › Sparepart | Nama, satuan, dan **stok** (tanpa harga). Stok berkurang saat petugas mencatat sparepart terpakai dan kembali bila entrinya dibatalkan; pemakaian melebihi stok ditolak. Isi stok saat barang masuk. |
| Master Data › Kebijakan SLA & Kalender Kerja | Target respons/penyelesaian per prioritas (bisa khusus bidang/jenis/unit), jam kerja, hari libur |
| Pengaturan › Preferensi notifikasi | Kejadian per role: tidak dikirim / inbox / inbox + push |
| Master Data › Lisensi | Daftar lisensi dan tanggal berakhirnya (kosongkan bila tanpa batas). Admin mendapat notifikasi **Lisensi segera habis** 30, 14, 7, dan 1 hari sebelumnya, pada hari berakhir, lalu tiap 7 hari. Setelah diperpanjang, **perbarui tanggal berakhir** agar pengingat berhenti dan dimulai lagi untuk periode baru; lisensi yang tidak diperpanjang, nonaktifkan. Aktifkan push di perangkat (Notifikasi › Pengaturan) agar pengingat muncul di HP. Jangan simpan kunci lisensi di catatan. |

### Kajian kebutuhan perangkat/sistem baru

Kajian hanya diinput oleh **Kepala Instalasi IT**. Unit meminta perangkat atau
sistem/aplikasi baru lewat form lapor (QR) seperti biasa, dengan memilih
**Permintaan perangkat baru** (Administrasi & Inventaris) atau **Usulan sistem atau
fitur baru** (System Developer). Permintaan masuk sebagai tiket berprioritas Rendah
tanpa pertanyaan dampak. Jenis lain bisa ditandai lewat kolom **Permintaan
kebutuhan** di Master Data › Jenis Gangguan.

1. Kepala mendapat notifikasi **Permintaan baru**. Buka tiketnya.
2. Bila perlu ditindaklanjuti, tekan **Buat kajian** di panel Kajian. Jenis, judul,
   ringkasan, unit, dan pengusul terisi dari tiket; sesuaikan bila perlu.
3. Isi **Barang yang diminta** (nama, jumlah, satuan), mis. Printer 2 unit dan
   Tablet 1 unit. Untuk sistem/aplikasi, isi modul atau fitur yang diminta.
4. Lampirkan dokumen kajian (PDF/Word/Excel, maks. 10 MB). Bila ada, isi juga
   **Tautan** (mis. e-katalog atau Google Drive). Lalu tekan **Simpan kajian**.
   Kajian langsung tersimpan sebagai arsip dan tertaut ke tiketnya.

**Unit pengusul terlewat?** Di halaman kajian, bagian Keterangan, tekan **Tambah unit**
(atau **Ubah unit**), pilih unitnya, lalu **Simpan**. Unit ini dipakai di daftar,
filter, dan Rekap kajian per unit. Perubahan tercatat di jejak audit.

**Tautan kajian.** Di bawah dokumen kajian, tekan **Tambah tautan** (atau **Ubah tautan**),
tempel alamatnya, lalu **Simpan**. Kosongkan untuk menghapus. Tautan harus berupa
alamat http/https dan dibuka di tab baru. Perubahan tercatat di jejak audit.

**Realisasi kajian.** Di bagian **Rincian & realisasi barang** pada halaman kajian:

- Saat barang datang, pilih **Barang datang**, barangnya, jumlah, dan tanggal.
  Keterangan bisa diisi no. BAST/faktur.
- Saat barang dipasang/diserahkan ke unit, pilih **Diserahkan ke user** dan isi
  unit/penerima di keterangan (wajib).
- Jumlah tidak bisa melebihi yang diminta (datang) atau yang sudah datang
  (diserahkan). Catatan yang salah dapat **Dibatalkan** dari riwayat; batalkan
  penyerahan dulu sebelum membatalkan barang datangnya.
- Barang bisa ditambah kapan saja, dan dihapus selama belum punya catatan.

Status kajian dihitung otomatis:

| Status | Artinya |
|---|---|
| Belum terealisasi | Belum ada barang yang datang (masih sebatas permintaan) |
| Terealisasi sebagian | Sebagian barang sudah datang |
| Menunggu distribusi | Semua barang sudah datang, belum semuanya diserahkan ke user |
| Selesai | Semua barang sudah diserahkan ke user |

Kajian juga bisa diinput tanpa tiket dari menu **Kajian** › **+ Input kajian**.
Tidak ada persetujuan atau penolakan di SIKAT; kajian bisa dicari menurut nomor,
judul, unit, atau nomor tiket, dan difilter menurut status realisasi. Rekapnya ada di
**Laporan › Kajian**: **Kajian kebutuhan** (per barang: diminta, datang, diserahkan)
dan **Rekap kajian per unit**, bisa diunduh Excel/PDF. Dokumen kajian disimpan di
folder `storage/kajian` dan tidak dihapus otomatis.

Gunakan laporan **Pemilahan jenis gangguan** secara berkala: keterangan pelapor
yang memilih "Lainnya" menunjukkan jenis gangguan baru yang perlu ditambahkan.

## 4. Backup & pemulihan

- Menu **Backup**: riwayat backup harian (waktu, ukuran, SHA-256), *Backup
  sekarang*, dan *Uji restore* (memulihkan ke database sementara lalu
  membandingkan isinya). Lakukan uji restore minimal sebulan sekali dan setelah
  update versi.
- Dashboard Admin menandai bila backup terakhir gagal atau lebih dari sehari lalu.
- Lampiran (foto/PDF) dan dokumen kajian tidak termasuk backup database — pastikan folder
  `storage/attachments` dan `storage/kajian` ikut disalin off-site (DEPLOYMENT.md §5).

## 5. Pemantauan sistem

Dashboard Admin → **Status sistem**: database & versi migrasi, worker latar
belakang, antrean notifikasi, Web Push, koordinator bidang, integrasi SIMRS,
backup. Kuning/merah = perlu perhatian.

**Jejak Audit**: login, perubahan master data/konfigurasi/pengguna, ekspor laporan,
impor, backup — tidak dapat diubah atau dihapus.

## 6. Integrasi SIMRS

**Ruangan** diambil dari API SIMRS tiap jam. API hanya memberi nomor departemen,
jadi tentukan sekali unit SIKAT untuk setiap departemen:

1. Buka **Master Data › Ruangan › Ruangan dari SIMRS**. Setiap kartu menampilkan
   nomor departemen SIMRS beserta daftar ruangannya.
2. Pilih unit SIKAT, atau ketik nama unit baru (dibuat otomatis). Beberapa
   departemen boleh masuk ke unit yang sama, misalnya semua gudang.
3. Tekan **Simpan pemetaan & sinkronkan**. Departemen yang dibiarkan "Belum
   dipetakan" tidak diambil ruangannya.

Ruangan tidak lagi ditambah manual; ruangan baru dibuat di SIMRS dan muncul paling
lambat satu jam kemudian (atau tekan *Sinkron sekarang*). Unit dan nama ruangan dari
SIMRS terkunci; **gedung/lantai** dan **layanan kritis** tetap diatur di SIKAT.
Ruangan yang dihapus di SIMRS dinonaktifkan, tidak dihapus. Ruangan lokal lama yang
tidak ada di SIMRS tetap aktif: nonaktifkan bila tidak dipakai lagi.

Unit dan perangkat masih dikelola di SIKAT. Rincian, termasuk informasi yang perlu diminta dari
tim SIMRS: INTEGRATION.md. Halaman impor CSV tersedia di `/app/integrations`
(tidak tampil di menu) bila sewaktu-waktu dibutuhkan untuk data massal.

## 7. Keamanan & privasi

- Jangan menyimpan data pasien/rekam medis di SIKAT; formulir sudah memperingatkan
  pelapor. Hapus foto/PDF yang terlanjur memuat data pasien (Pengguna dengan hak
  terkait dapat menyembunyikan dari pelapor; laporkan ke Admin untuk penghapusan).
- Lampiran tiket (foto dan PDF) dihapus otomatis setelah masa simpan (default 2 tahun setelah tiket
  ditutup); data tiket tetap.
- Rahasia (DSN, kunci VAPID) hanya di file `.env` server (izin 600).
- Ringkasan audit keamanan: SECURITY.md.
