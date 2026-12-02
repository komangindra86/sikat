package simrs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// RuangConfig: endpoint daftar ruangan SIMRS (sysadmin/get-ruang) dan kredensialnya
// (token & cookie yang sama dengan API pegawai).
type RuangConfig struct {
	URL     string
	Token   string
	Cookie  string
	Timeout time.Duration
}

// Ruang adalah satu ruangan SIMRS. DepartemenID = objectdepartemenfk; nama
// departemen tidak tersedia di API, sehingga dipetakan manual ke unit SIKAT.
type Ruang struct {
	ID           int64
	Nama         string
	DepartemenID int64
}

// RuangAPI membaca daftar ruangan dari SIMRS.
type RuangAPI struct {
	cfg    RuangConfig
	client *http.Client
}

// NewRuang mengembalikan nil bila URL atau token belum diisi (sinkron ruangan nonaktif).
func NewRuang(cfg RuangConfig) *RuangAPI {
	if cfg.URL == "" || cfg.Token == "" {
		return nil
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 30 * time.Second
	}
	return &RuangAPI{cfg: cfg, client: &http.Client{Timeout: cfg.Timeout}}
}

// Rooms mengambil seluruh ruangan dari SIMRS.
func (a *RuangAPI) Rooms(ctx context.Context) ([]Ruang, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.cfg.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("token", headerValue("token", a.cfg.Token))
	if a.cfg.Cookie != "" {
		req.Header.Set("Cookie", headerValue("Cookie", a.cfg.Cookie))
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("koneksi ke SIMRS: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("membaca respons SIMRS: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("SIMRS menjawab HTTP %d", resp.StatusCode)
	}
	return ParseRuang(body)
}

// ParseRuang membaca respons get-ruang: {"response":{"ruangan":[{id, namaruangan,
// objectdepartemenfk}]}}. Nama dirapikan (spasi ganda/di ujung dibuang); baris tanpa
// id, nama, atau departemen dilewati. Diurutkan per departemen lalu nama.
func ParseRuang(body []byte) ([]Ruang, error) {
	var wrap struct {
		Response struct {
			Ruangan []struct {
				ID         json.Number `json:"id"`
				Nama       string      `json:"namaruangan"`
				Departemen json.Number `json:"objectdepartemenfk"`
			} `json:"ruangan"`
		} `json:"response"`
	}
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.UseNumber()
	if err := dec.Decode(&wrap); err != nil {
		return nil, errors.New("respons SIMRS bukan daftar ruangan")
	}
	var out []Ruang
	seen := map[int64]bool{}
	for _, r := range wrap.Response.Ruangan {
		id, err1 := r.ID.Int64()
		dept, err2 := r.Departemen.Int64()
		nama := strings.Join(strings.Fields(r.Nama), " ")
		if err1 != nil || err2 != nil || id <= 0 || dept <= 0 || nama == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, Ruang{ID: id, Nama: nama, DepartemenID: dept})
	}
	if len(out) == 0 {
		return nil, errors.New("daftar ruangan dari SIMRS kosong")
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].DepartemenID != out[j].DepartemenID {
			return out[i].DepartemenID < out[j].DepartemenID
		}
		return strings.ToLower(out[i].Nama) < strings.ToLower(out[j].Nama)
	})
	return out, nil
}
