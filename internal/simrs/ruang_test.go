package simrs_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"sikat/internal/simrs"
)

func TestParseRuang(t *testing.T) {
	body := `{"metaData":{"code":200},"response":{"ruangan":[
		{"id":389,"namaruangan":"KEDOKTERAN NUKLIR TERAPI","objectdepartemenfk":27},
		{"id":361,"namaruangan":"  IGD   ","objectdepartemenfk":9},
		{"id":210,"namaruangan":"POLI KULIT","objectdepartemenfk":18},
		{"id":200,"namaruangan":"POLI GIGI","objectdepartemenfk":18},
		{"id":200,"namaruangan":"GANDA","objectdepartemenfk":18},
		{"id":0,"namaruangan":"TANPA ID","objectdepartemenfk":18},
		{"id":5,"namaruangan":"","objectdepartemenfk":18},
		{"id":6,"namaruangan":"TANPA DEPT","objectdepartemenfk":null}
	],"jenispelayanan":[{"id":1,"jenispelayanan":"REGULER"}]}}`
	got, err := simrs.ParseRuang([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	want := []simrs.Ruang{{361, "IGD", 9}, {200, "POLI GIGI", 18}, {210, "POLI KULIT", 18}, {389, "KEDOKTERAN NUKLIR TERAPI", 27}}
	if len(got) != len(want) {
		t.Fatalf("ruangan valid: %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("[%d] = %+v, ingin %+v", i, got[i], want[i])
		}
	}
	for _, bad := range []string{`{"response":{"ruangan":[]}}`, `<html>`, `{"metaData":{"code":401}}`} {
		if _, err := simrs.ParseRuang([]byte(bad)); err == nil {
			t.Errorf("respons %q harus error", bad)
		}
	}
}

func TestRuangAPISendsCredentials(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("token") != "rahasia" || r.Header.Get("Cookie") != "sesi=1" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"metaData":{"message":"Required Auth","code":401}}`))
			return
		}
		_, _ = w.Write([]byte(`{"response":{"ruangan":[{"id":1,"namaruangan":"IGD","objectdepartemenfk":9}]}}`))
	}))
	defer srv.Close()
	if simrs.NewRuang(simrs.RuangConfig{URL: srv.URL}) != nil {
		t.Fatal("tanpa token, API ruangan nonaktif")
	}
	got, err := simrs.NewRuang(simrs.RuangConfig{URL: srv.URL, Token: "token: rahasia", Cookie: "sesi=1"}).Rooms(context.Background())
	if err != nil || len(got) != 1 || got[0].Nama != "IGD" {
		t.Fatalf("ambil ruangan: %+v %v", got, err)
	}
	if _, err := simrs.NewRuang(simrs.RuangConfig{URL: srv.URL, Token: "salah"}).Rooms(context.Background()); err == nil {
		t.Fatal("HTTP 401 harus error")
	}
}
