package tickets

import (
	"errors"
	"fmt"
	"net/http"

	"sikat/internal/attachments"
)

// parsePhotos membaca field "photos" dari form multipart yang sudah diparse.
// Mengembalikan pesan error untuk pengguna bila ada lampiran (foto/PDF) yang ditolak.
func parsePhotos(r *http.Request, maxFiles int, maxBytes int64) ([]Photo, string, error) {
	if r.MultipartForm == nil {
		return nil, "", nil
	}
	files := r.MultipartForm.File["photos"]
	var nonEmpty int
	for _, fh := range files {
		if fh.Size > 0 {
			nonEmpty++
		}
	}
	if nonEmpty > maxFiles {
		return nil, fmt.Sprintf("Maksimal %d lampiran.", maxFiles), nil
	}
	var out []Photo
	for _, fh := range files {
		if fh.Size == 0 {
			continue
		}
		if fh.Size > maxBytes {
			return nil, fmt.Sprintf("File %q melebihi %d MB.", truncate(fh.Filename, 40), maxBytes>>20), nil
		}
		f, err := fh.Open()
		if err != nil {
			return nil, "", err
		}
		p, err := attachments.Process(f, maxBytes)
		f.Close()
		switch {
		case errors.Is(err, attachments.ErrNotImage), errors.Is(err, attachments.ErrBadImage),
			errors.Is(err, attachments.ErrHugeImage), errors.Is(err, attachments.ErrTooLarge):
			return nil, fmt.Sprintf("File %q ditolak: %s.", truncate(fh.Filename, 40), err.Error()), nil
		case err != nil:
			return nil, "", err
		}
		out = append(out, Photo{Processed: p, OriginalName: fh.Filename})
	}
	return out, "", nil
}

// serveAttachment menyajikan lampiran (foto atau PDF) dari penyimpanan dengan header aman.
func serveAttachment(w http.ResponseWriter, r *http.Request, store attachments.Store, key string) error {
	return store.Serve(w, r, key)
}
