// Package attachments memproses dan menyimpan lampiran (foto atau PDF).
//
// Setiap foto:
//   - diverifikasi dari isi file (magic bytes), bukan ekstensi;
//   - ditolak bila dimensinya tidak wajar (mencegah "decompression bomb");
//   - diperkecil bila terlalu besar, lalu di-encode ulang menjadi JPEG sehingga
//     metadata EXIF/GPS dan data tersembunyi lain terbuang;
//
// PDF diverifikasi dari isi file (diawali "%PDF-") dan disimpan apa adanya.
// Semua lampiran:
//   - disimpan di luar webroot dengan nama acak dan hanya disajikan lewat handler
//     yang memeriksa hak akses.
package attachments

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png" // registrasi decoder PNG
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // registrasi decoder WebP
)

// Batas pemrosesan gambar.
const (
	MaxPixels   = 40_000_000 // ±40 megapiksel
	MaxLongEdge = 1920
	jpegQuality = 82
)

// Error yang ditampilkan ke pengguna.
var (
	ErrTooLarge    = errors.New("ukuran foto melebihi batas")
	ErrNotImage    = errors.New("file bukan foto (JPG, PNG, WebP) atau PDF")
	ErrBadImage    = errors.New("foto rusak atau tidak dapat dibaca")
	ErrHugeImage   = errors.New("resolusi foto terlalu besar")
	allowedSniffed = map[string]bool{"image/jpeg": true, "image/png": true, "image/webp": true}
)

// MimePDF adalah jenis lampiran dokumen PDF.
const MimePDF = "application/pdf"

// Accept adalah nilai atribut accept untuk input lampiran.
const Accept = "image/jpeg,image/png,image/webp,application/pdf,.pdf"

// Processed adalah lampiran yang sudah dibersihkan dan siap disimpan.
type Processed struct {
	Data   []byte
	Width  int
	Height int
	SHA256 [32]byte
	Mime   string
}

// IsPDF: lampiran berupa dokumen PDF (bukan foto).
func (p Processed) IsPDF() bool { return p.Mime == MimePDF }

// Ext adalah ekstensi file penyimpanan.
func (p Processed) Ext() string {
	if p.IsPDF() {
		return "pdf"
	}
	return "jpg"
}

// Process membaca lampiran (maksimal maxBytes) dan memvalidasinya. Foto diperkecil
// dan di-encode ulang menjadi JPEG; PDF disimpan apa adanya.
func Process(r io.Reader, maxBytes int64) (Processed, error) {
	raw, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return Processed{}, err
	}
	if int64(len(raw)) > maxBytes {
		return Processed{}, ErrTooLarge
	}
	if len(raw) > 0 && bytes.HasPrefix(raw, []byte("%PDF-")) {
		return Processed{Data: raw, SHA256: sha256.Sum256(raw), Mime: MimePDF}, nil
	}
	if len(raw) == 0 || !allowedSniffed[http.DetectContentType(raw)] {
		return Processed{}, ErrNotImage
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return Processed{}, ErrBadImage
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > MaxPixels {
		return Processed{}, ErrHugeImage
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return Processed{}, ErrBadImage
	}

	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > MaxLongEdge || h > MaxLongEdge {
		if w >= h {
			h = h * MaxLongEdge / w
			w = MaxLongEdge
		} else {
			w = w * MaxLongEdge / h
			h = MaxLongEdge
		}
		if w < 1 {
			w = 1
		}
		if h < 1 {
			h = 1
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	// Latar putih untuk gambar transparan (PNG/WebP) karena JPEG tidak punya alfa.
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, b, xdraw.Over, nil)

	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return Processed{}, err
	}
	return Processed{Data: out.Bytes(), Width: w, Height: h, SHA256: sha256.Sum256(out.Bytes()), Mime: "image/jpeg"}, nil
}

// Store menyimpan file di folder lokal.
type Store struct {
	Dir string
}

// Save menulis foto JPEG dengan nama acak di subfolder tahun/bulan dan mengembalikan kuncinya.
func (s Store) Save(data []byte, now time.Time) (string, error) {
	return s.SaveExt(data, now, "jpg")
}

// SaveExt seperti Save dengan ekstensi file sendiri (mis. "pdf" untuk dokumen kajian).
func (s Store) SaveExt(data []byte, now time.Time, ext string) (string, error) {
	if ext == "" || strings.ContainsAny(ext, "./\\") {
		return "", errors.New("ekstensi file tidak valid")
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	key := fmt.Sprintf("%04d/%02d/%s.%s", now.Year(), int(now.Month()), hex.EncodeToString(b), ext)
	full := filepath.Join(s.Dir, filepath.FromSlash(key))
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		return "", err
	}
	f, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return "", err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(full)
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(full)
		return "", err
	}
	return key, nil
}

// path mengubah kunci menjadi path aman di dalam Dir.
func (s Store) path(key string) (string, error) {
	if key == "" || strings.Contains(key, "..") || strings.HasPrefix(key, "/") || strings.Contains(key, "\\") {
		return "", errors.New("kunci file tidak valid")
	}
	return filepath.Join(s.Dir, filepath.FromSlash(key)), nil
}

// Serve menyajikan lampiran dengan header aman; jenisnya dari ekstensi kunci.
// File yang sudah tidak ada dijawab 404.
func (s Store) Serve(w http.ResponseWriter, r *http.Request, key string) error {
	f, err := s.Open(key)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.NotFound(w, r)
			return nil
		}
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	name := key[strings.LastIndex(key, "/")+1:]
	if strings.HasSuffix(key, ".pdf") {
		w.Header().Set("Content-Type", MimePDF)
		w.Header().Set("Content-Disposition", `inline; filename="lampiran.pdf"`)
	} else {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Content-Disposition", "inline")
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeContent(w, r, name, st.ModTime().Truncate(time.Second), f)
	return nil
}

// Open membuka file untuk disajikan.
func (s Store) Open(key string) (*os.File, error) {
	p, err := s.path(key)
	if err != nil {
		return nil, err
	}
	return os.Open(p)
}

// Remove menghapus file (dipakai untuk membersihkan file bila transaksi gagal).
func (s Store) Remove(key string) {
	if p, err := s.path(key); err == nil {
		_ = os.Remove(p)
	}
}

// Check memastikan folder penyimpanan dapat ditulisi (dipanggil saat start).
func (s Store) Check() error {
	if err := os.MkdirAll(s.Dir, 0o750); err != nil {
		return fmt.Errorf("folder lampiran %s tidak dapat dibuat: %w", s.Dir, err)
	}
	f, err := os.CreateTemp(s.Dir, ".tulis-uji-*")
	if err != nil {
		return fmt.Errorf("folder lampiran %s tidak dapat ditulisi: %w", s.Dir, err)
	}
	name := f.Name()
	f.Close()
	return os.Remove(name)
}
