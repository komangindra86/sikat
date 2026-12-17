# SIKAT — Panduan Pengguna

SIKAT (Sistem Informasi Kelola Aduan & Tindak Lanjut) dipakai untuk melaporkan
gangguan IT dan memantau penanganannya. Panduan ini untuk **pelapor** (semua
pegawai), **petugas IT**, dan **koordinator IT**. Admin IT: lihat ADMIN_GUIDE.md.

---

## 1. Pelapor (pegawai rumah sakit) — tanpa login

### Melaporkan gangguan

1. **Scan QR** yang tertempel di ruangan atau di perangkat dengan kamera HP.
   Lokasi (dan perangkat, bila QR perangkat) terisi otomatis. Bila memakai
   **QR global** (poster "Ada gangguan IT?" di area umum), pilih sendiri **unit**
   dan **ruangan** tempat gangguan terjadi.
2. Isi formulir singkat:
   - **Nama** dan **unit/bagian** Anda. Ketik minimal 3 huruf nama Anda lalu pilih
     dari saran, atau isi bebas. Nama diingat di HP untuk laporan berikutnya.
   - **Apa masalahnya?** Pilih **bagian** yang paling sesuai (Pelayanan & Support,
     Administrasi & Inventaris, Mutu, ERM, System Developer, Keamanan Sistem), lalu
     pilih masalahnya. Tiap bagian punya pilihan **Lainnya** untuk masalah yang tidak
     ada di daftar. *Tidak yakin bagiannya? Pilih **Lainnya / tidak yakin** di paling
     bawah lalu ceritakan, tim IT akan memilahnya.*
   - **Ceritakan kendalanya** (wajib), apakah pelayanan terganggu, siapa yang terdampak.
     Pertanyaan menyesuaikan masalah yang dipilih: untuk permintaan seperti amprah
     link Zoom cukup **Jelaskan permintaannya** (tanggal, jam, nama kegiatan).
   - Foto atau PDF (opsional, mis. nota dinas). **Jangan memotret layar/kertas yang menampilkan data pasien**,
     dan jangan menulis nama pasien, nomor rekam medis, atau diagnosis.
3. Tekan **Kirim laporan**. Anda mendapat **nomor tiket** dan **link pemantauan**.
   Simpan link tersebut (salin atau bagikan ke diri sendiri) — hanya pemegang link
   yang dapat melihat tiket.

### Memantau & mengonfirmasi

- Buka link pemantauan untuk melihat status: Baru Masuk → Diterima → Sedang
  Dikerjakan → (Tertunda) → Selesai → Ditutup. Halaman diperbarui otomatis.
- Anda dapat **menambah keterangan** bila ada informasi baru.
- Setelah petugas menyelesaikan, **Tindakan petugas** tampil sesuai format yang ditulis
  petugas; tekan **Salin** untuk menyalinnya (mis. ke WA atau catatan). Teks ini tetap
  terlihat setelah tiket ditutup.
- Jawab **"Apakah masalah sudah teratasi?"**:
  *Sudah beres* menutup tiket; *Belum beres* (beri alasan) membuka kembali tiket.
  Bila tidak dijawab, tiket ditutup otomatis setelah 3 hari.

Tidak bisa scan QR? Hubungi IT lewat telepon/WA — petugas akan mencatatkan
laporan Anda.

### Meminta perangkat atau sistem baru

1. Scan QR lapor, lalu pilih **Administrasi & Inventaris › Permintaan perangkat baru**
   atau **System Developer › Usulan sistem atau fitur baru**.
2. Di **Jelaskan permintaannya**, tulis apa yang dibutuhkan, berapa banyak, dan
   untuk apa, lalu kirim. Permintaan tercatat sebagai tiket; simpan link statusnya.
3. Kepala Instalasi IT meninjau permintaan dan, bila perlu, menyusun kajian
   kebutuhannya. Tidak perlu mengirim dokumen kajian lewat form.

---

## 2. Petugas IT

Masuk di alamat SIKAT dengan akun dari Admin IT. Login pertama wajib mengganti
password. Di HP, SIKAT dapat dipasang seperti aplikasi (menu browser → *Instal
aplikasi* / *Tambah ke Layar Utama*).

### Beranda

Ringkasan: tiket **tersedia untuk saya** (sesuai kompetensi), **tiket saya**,
sedang dikerjakan, tertunda, selesai bulan ini, tiket kritis, **SLA mendekati
batas**, dan beban kerja tim. Panel **Kegiatan saya** menampilkan kegiatan Anda yang
direncanakan atau sedang berlangsung; klik untuk membuka detailnya. Hanya Kepala
Instalasi yang melihat kegiatan semua petugas, juga panel **Kajian belum selesai**.
Petugas dan koordinator hanya melihat kegiatan mereka sendiri.

### Antrean & mengambil tiket

- Menu **Tiket** → tab *Antrean*: tiket baru sesuai bidang kompetensi Anda (centang
  *Tampilkan semua bidang* untuk melihat semua). Tiket **Perlu dipilah** (di luar
  daftar) tampil untuk semua petugas.
- Tekan **Ambil tiket**. Satu tiket hanya punya satu penanggung jawab; bila dua
  petugas menekan bersamaan, hanya satu yang berhasil.
- Tab **Tiket saya** memuat semua tiket yang Anda ambil, baik yang masih ditangani
  maupun yang sudah selesai. Gunakan **Semua**, **Belum selesai**, atau **Sudah selesai**
  (angka di tombol = jumlah tiketnya).
  - Tiket yang masih ditangani tampil di atas, disusul tiket yang sudah selesai
    (terbaru di atas).
  - Tiket selesai diberi keterangan *Diselesaikan … · menunggu konfirmasi pelapor*
    atau *Selesai & ditutup …*.

### Mengerjakan tiket

Di halaman detail tiket:

| Tindakan | Keterangan |
|---|---|
| **Mulai kerjakan** | Status → Sedang Dikerjakan |
| **Tunda** | Pilih alasan (mis. menunggu sparepart); SLA berhenti hanya bila alasan & kebijakan mengizinkan |
| **Lanjutkan** | Kembali dikerjakan |
| **Selesaikan** | Isi tindakan (boleh pakai template), hasil, waktu layanan pulih; untuk perangkat: sparepart dan jumlahnya (stok berkurang otomatis; sparepart yang habis tidak bisa dipilih), biaya jasa/vendor, kondisi perangkat. Riwayat perangkat terisi otomatis. |
| **Kembalikan ke antrean** | Bila tidak dapat menangani |
| **Tambah anggota pendukung** | Petugas lain ikut menangani |
| **Koreksi jenis gangguan** | Bila jenis yang dipilih pelapor keliru; tiket pindah ke bidang yang tepat |
| **Koreksi lokasi** | Kartu **Lokasi**, bila pelapor salah memilih unit atau ruangan. Pilih unit dan ruangan yang benar, lalu isi alasannya. Tercatat di histori. Penanggung jawab, petugas pendukung, koordinator bidang, dan Kepala Instalasi dapat mengoreksi. |
| **Catatan & lampiran** | Catatan internal tim, atau catatan yang terlihat pelapor. Lampiran boleh foto atau PDF (centang *Tampilkan ke pelapor* bila perlu). Teks penyelesaian punya tombol **Salin**. |

Panel **SLA** menunjukkan sisa waktu respons/penyelesaian (hijau aman, kuning
hampir habis, merah terlambat).

### Mencatat tiket dari telepon/WA/datang langsung

Menu Tiket → **Catat tiket**. Pilih sumber laporan, lokasi, perangkat, dan nama
pelapor (ketik untuk memilih dari daftar pegawai SIMRS, atau isi bebas bila
namanya tidak ada). Anda dapat langsung
mengambil tiket tersebut dan membagikan link pemantauan ke pelapor.

### Pelapor kehilangan link pemantauan

Buka detail tiket → kartu **Pelapor** → **Buat link pemantauan baru**. Salin atau
bagikan link yang muncul ke pelapor (mis. lewat WA). Link hanya ditampilkan sekali
dan link lama langsung tidak berlaku. Tombol ini tersedia untuk penanggung jawab,
petugas pendukung, petugas yang mencatat tiket, dan koordinator bidangnya.

### Kegiatan internal

Menu **Kegiatan**: catat pekerjaan di luar tiket (pemeliharaan rutin, instalasi,
backup server, rapat). Kegiatan masuk ke laporan koordinator dan, bila terkait
perangkat, ke riwayat perangkat.

- **Lampiran** kegiatan boleh foto atau PDF (mis. berita acara, penawaran harga).
- Lupa mengisi unit? Buka kegiatannya lalu tekan **Tambah unit** (atau **Ubah**),
  pilih Unit dan Ruangan, lalu simpan. Yang dapat mengubah: pembuat, pelaksana utama,
  dan Kepala Instalasi.
- Anda hanya melihat kegiatan yang Anda buat atau ikuti. Kepala Instalasi melihat
  kegiatan semua petugas.
- **Hapus kegiatan**: pembuat kegiatan dan Kepala Instalasi dapat menghapusnya, lewat
  tombol **Hapus** di detail kegiatan. Kegiatan, anggota, dan lampirannya terhapus permanen.
  Kegiatan yang sudah tercatat di riwayat perangkat tidak dapat dihapus; ubah
  statusnya menjadi **Dibatalkan**.

### Notifikasi

- Lonceng di menu menampilkan notifikasi belum dibaca (tiket baru sesuai
  kompetensi, penugasan, tiket tim yang ditunda/selesai/dibuka kembali, SLA).
- **Notifikasi › Pengaturan → Aktifkan notifikasi** agar push muncul di HP walau
  aplikasi ditutup (iPhone: pasang dulu ke Layar Utama). Isi notifikasi di layar
  kunci sengaja umum; detail terlihat setelah membuka aplikasi.
- Saat logout, perangkat berhenti menerima notifikasi akun Anda.

### Laporan pribadi

Menu **Laporan**: laporan berisi pekerjaan Anda sendiri, dapat diunduh Excel/PDF.

---

## 3. Koordinator IT

Semua kemampuan petugas, ditambah:

- **Bidang yang Anda koordinasi** (ditetapkan Admin). Beranda, antrean bawaan, dan
  notifikasi difokuskan ke bidang tersebut; Anda tetap dapat melihat semua tiket
  (*Tampilkan semua bidang*).
- Untuk tiket bidang Anda: **ambil alih**, **ubah prioritas** (dengan alasan),
  **batalkan**, **tutup**, **buka kembali**, atur anggota tim. Bidang tanpa
  koordinator dapat ditindak semua koordinator.
- **Pilah tiket Triase**: banner "N tiket perlu dipilah" di Beranda → buka tiket →
  *Pilah: tentukan jenis gangguan*. Koordinator & petugas bidang tujuan diberi tahu.
- **SLA**: dashboard tiket paling mendesak, eskalasi, dan laporan SLA bulanan.
- **Perangkat sering rusak**: peringatan dengan rekomendasi (evaluasi, pemeriksaan
  lanjutan, pertimbangan penggantian). Rekomendasi bukan keputusan — Anda yang
  memutuskan dan keputusan tercatat di riwayat perangkat.
- **Laporan**: 16 laporan termasuk **Laporan Koordinator IT** (pengganti
  spreadsheet: No, Tanggal, Unit/Bagian, Bidang, Kegiatan, Pelaksana, Pendukung,
  Status, Hasil/Keterangan — terisi otomatis dari tiket & kegiatan), rekap per
  bidang/unit/petugas/prioritas, SLA, waktu respons/penyelesaian, beban kerja,
  pemilahan jenis gangguan, downtime perangkat. Filter periode (WITA) dan unduh
  **Excel/PDF**. Baris laporan rinci tersusun dari yang terbaru di atas.
- **Kegiatan**: seperti petugas, Anda hanya melihat kegiatan yang Anda buat atau
  ikuti.

---

## 4. Pertanyaan umum

| Pertanyaan | Jawaban |
|---|---|
| Lupa password | Hubungi Admin IT untuk reset (password sementara, wajib diganti). |
| Akun terkunci | Terlalu banyak gagal login; tunggu beberapa menit atau hubungi Admin IT. |
| Link pemantauan hilang | Hubungi IT dengan menyebut nomor tiket. Petugas yang menangani (atau koordinator bidangnya) membuat link baru dan mengirimkannya; link lama tidak berlaku lagi. |
| Notifikasi tidak muncul di HP | Pastikan diaktifkan di Notifikasi › Pengaturan, izin notifikasi browser tidak diblokir, dan (iPhone) SIKAT dibuka dari Layar Utama. Notifikasi tetap tersedia di inbox. |
| Salah memilih jenis gangguan | Tidak masalah — petugas/koordinator akan mengoreksinya. |
