package makemkv

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

const sums = `-----BEGIN PGP SIGNED MESSAGE-----
Hash: SHA256

F4E609BD34042A95B82A37D036D099A96E4480FF43D2BBB0BEE009757BD74B72  Setup_MakeMKV_v2.0.0.exe
f1265e74875a186efdfbbbec7459a64e969033515e53cbc4d805f0a374f0a124  makemkv-bin-2.0.0.tar.gz
-----BEGIN PGP SIGNATURE-----
`

func TestLatest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/download/":
			w.Write([]byte(`<a href="/download/Setup_MakeMKV_v2.0.0.exe">Windows</a>`))
		case "/download/makemkv-sha-2.0.0.txt":
			w.Write([]byte(sums))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	Site = server.URL
	release, err := Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if release.Version != "2.0.0" || release.URL != server.URL+"/download/Setup_MakeMKV_v2.0.0.exe" ||
		release.SHA256 != "f4e609bd34042a95b82a37d036d099a96e4480ff43d2bbb0bee009757bd74b72" {
		t.Fatalf("got %+v", release)
	}
}

func TestLatestWithoutInstaller(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("nothing")) }))
	defer server.Close()
	Site = server.URL
	if _, err := Latest(context.Background()); err == nil {
		t.Fatal("expected an error")
	}
}

func TestInstallRefusesChecksumMismatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("not an installer")) }))
	defer server.Close()
	dir := t.TempDir() + "/makemkv"
	err := Release{Version: "2.0.0", URL: server.URL + "/x.exe", SHA256: "00"}.Install(context.Background(), dir)
	if err == nil {
		t.Fatal("expected a checksum error")
	}
}
