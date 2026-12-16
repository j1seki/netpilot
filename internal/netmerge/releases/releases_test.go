package releases

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestTransientGatewayFailure(t *testing.T) {
	var count atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if count.Add(1) == 1 {
			w.WriteHeader(http.StatusGatewayTimeout)
			return
		}
		if r.URL.Path == "/missing" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	b, err := get(t.Context(), srv.URL, "application/octet-stream", 10)
	if err != nil || string(b) != "ok" || count.Load() != 2 {
		t.Fatalf("retry returned %q, %v after %d requests", b, err, count.Load())
	}
	if _, err := get(t.Context(), srv.URL+"/missing", "application/octet-stream", 10); err == nil || count.Load() != 3 {
		t.Fatalf("expected a single request on 404, got %v and %d requests", err, count.Load())
	}
}

func TestUnpackOnlyReturnsKnownRegularFiles(t *testing.T) {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	w := tar.NewWriter(z)
	for _, f := range []struct{ name, content string }{{"./net-merge", "engine"}, {"../unrelated", "ignore"}} {
		if err := w.WriteHeader(&tar.Header{Name: f.name, Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(f.content))}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(f.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	files, err := unpack(b.Bytes(), "linux")
	if err != nil || len(files) != 1 || string(files["net-merge"]) != "engine" {
		t.Fatalf("unpack = %v, %v", files, err)
	}
}

func TestReleaseRequiresPlatformAssetAndDigest(t *testing.T) {
	r := Release{Tag: "v0.3.7", Assets: []Asset{{Name: "net-merge-linux-aarch64.tar.gz", Digest: "sha256:"}}}
	if _, ok := r.asset("linux", "arm64"); ok {
		t.Fatal("missing digest accepted")
	}
	r.Assets[0].Digest += "b0dafa703b5dceec7f8daf935cbfad849f085701ffcc9dfa2ae67a60744b5796"
	if _, ok := r.asset("linux", "arm64"); !ok {
		t.Fatal("valid asset was rejected")
	}
	if _, ok := r.asset("linux", "amd64"); ok {
		t.Fatal("wrong architecture was accepted")
	}
	r.Prerelease = true
	if _, ok := r.asset("linux", "arm64"); ok {
		t.Fatal("prerelease was accepted")
	}
}
