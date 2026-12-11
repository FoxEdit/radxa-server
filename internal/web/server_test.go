package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testServer(t *testing.T) *Server {
	t.Helper()
	base := t.TempDir()
	data := filepath.Join(base, "data")
	usb := filepath.Join(base, "usb")
	if err := os.Mkdir(data, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(usb, 0700); err != nil {
		t.Fatal(err)
	}
	server, err := New(data, usb)
	if err != nil {
		t.Fatal(err)
	}
	return server
}

func call(s *Server, method, url, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, url, strings.NewReader(body))
	r.Host = "192.168.50.1"
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func TestFileOperationsAndRange(t *testing.T) {
	s := testServer(t)
	if got := call(s, http.MethodPost, "/api/v1/directories?volume=internal&path=docs", "").Code; got != 201 {
		t.Fatalf("mkdir: %d", got)
	}
	url := "/api/v1/content?volume=internal&path=docs%2Ffile.txt"
	if got := call(s, http.MethodPut, url, "abcdef").Code; got != 201 {
		t.Fatalf("upload: %d", got)
	}
	if got := call(s, http.MethodPut, url, "other").Code; got != 409 {
		t.Fatalf("overwrite guard: %d", got)
	}
	list := call(s, http.MethodGet, "/api/v1/files?volume=internal&path=docs", "")
	if list.Code != 200 {
		t.Fatalf("list: %d", list.Code)
	}
	var entries []Entry
	if err := json.Unmarshal(list.Body.Bytes(), &entries); err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name != "file.txt" || entries[0].Size != 6 {
		t.Fatalf("entries: %+v", entries)
	}
	r := httptest.NewRequest(http.MethodGet, url, nil)
	r.Host = "192.168.50.1"
	r.Header.Set("Range", "bytes=2-4")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != 206 || w.Body.String() != "cde" {
		t.Fatalf("range: %d %q", w.Code, w.Body.String())
	}
	if got := call(s, http.MethodDelete, "/api/v1/files?volume=internal&path=docs%2Ffile.txt", "").Code; got != 204 {
		t.Fatalf("delete: %d", got)
	}
	if got := call(s, http.MethodDelete, "/api/v1/files?volume=internal&path=docs", "").Code; got != 204 {
		t.Fatalf("delete dir: %d", got)
	}
}

func TestStorageBoundaryAndHost(t *testing.T) {
	s := testServer(t)
	for _, url := range []string{
		"/api/v1/files?volume=internal&path=..%2F..",
		"/api/v1/files?volume=USB1",
		"/api/v1/content?volume=internal&path=%2Fetc%2Fpasswd",
	} {
		if got := call(s, http.MethodGet, url, "").Code; got < 400 {
			t.Fatalf("accepted %s: %d", url, got)
		}
	}
	r := httptest.NewRequest(http.MethodGet, "/api/v1/volumes", nil)
	r.Host = "attacker.example"
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("unknown host: %d", w.Code)
	}
	r = httptest.NewRequest(http.MethodPut, "/api/v1/content?volume=internal&path=x", strings.NewReader("x"))
	r.Host = "192.168.50.1"
	r.Header.Set("Origin", "http://attacker.example")
	w = httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("foreign origin: %d", w.Code)
	}
	index := call(s, http.MethodGet, "/", "")
	if index.Code != 200 || !strings.Contains(index.Body.String(), "Radxa Files") {
		t.Fatalf("static site: %d", index.Code)
	}
	if !strings.Contains(index.Body.String(), "/vendor/bulma-1.0.4.min.css") {
		t.Fatal("site does not load local Bulma")
	}
	css := call(s, http.MethodGet, "/vendor/bulma-1.0.4.min.css", "")
	if css.Code != 200 || css.Body.Len() < 600000 || css.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("local Bulma: %d, %d bytes, cache %q", css.Code, css.Body.Len(), css.Header().Get("Cache-Control"))
	}
	if _, err := io.ReadAll(index.Body); err != nil {
		t.Fatal(err)
	}
}

func TestPreviewAndHead(t *testing.T) {
	s := testServer(t)
	imageURL := "/api/v1/content?volume=internal&path=photo.png"
	image := "\x89PNG\r\n\x1a\n" + strings.Repeat("x", 24)
	if got := call(s, http.MethodPut, imageURL, image).Code; got != 201 {
		t.Fatalf("upload image: %d", got)
	}
	preview := call(s, http.MethodGet, "/api/v1/preview?volume=internal&path=photo.png", "")
	if preview.Code != 200 || preview.Header().Get("Content-Type") != "image/png" || preview.Header().Get("Content-Disposition") != "inline" || preview.Body.String() != image {
		t.Fatalf("preview: %d, %q, %q", preview.Code, preview.Header().Get("Content-Type"), preview.Header().Get("Content-Disposition"))
	}
	download := call(s, http.MethodGet, imageURL, "")
	if !strings.HasPrefix(download.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("download disposition: %q", download.Header().Get("Content-Disposition"))
	}
	head := call(s, http.MethodHead, imageURL, "")
	if head.Code != 200 || head.Body.Len() != 0 || head.Header().Get("Content-Length") != "32" {
		t.Fatalf("HEAD: %d, %d bytes, length %q", head.Code, head.Body.Len(), head.Header().Get("Content-Length"))
	}
	if got := call(s, http.MethodHead, "/api/v1/content?volume=internal&path=missing.png", "").Code; got != 404 {
		t.Fatalf("missing HEAD: %d", got)
	}
	if got := call(s, http.MethodPut, "/api/v1/content?volume=internal&path=page.svg", "<svg onload='alert(1)'></svg>").Code; got != 201 {
		t.Fatalf("upload SVG: %d", got)
	}
	if got := call(s, http.MethodGet, "/api/v1/preview?volume=internal&path=page.svg", "").Code; got != 415 {
		t.Fatalf("SVG preview: %d", got)
	}
}

func TestMoveStorageAndEjectGuard(t *testing.T) {
	s := testServer(t)
	for _, folder := range []string{"first", "second"} {
		if got := call(s, http.MethodPost, "/api/v1/directories?volume=internal&path="+folder, "").Code; got != 201 {
			t.Fatalf("mkdir %s: %d", folder, got)
		}
	}
	if got := call(s, http.MethodPut, "/api/v1/content?volume=internal&path=first%2Ffile.txt", "data").Code; got != 201 {
		t.Fatalf("upload: %d", got)
	}
	moveURL := "/api/v1/move?volume=internal"
	if got := call(s, http.MethodPost, moveURL, `{"from":"first/file.txt","to":"second/renamed.txt"}`).Code; got != 204 {
		t.Fatalf("move: %d", got)
	}
	if got := call(s, http.MethodGet, "/api/v1/content?volume=internal&path=second%2Frenamed.txt", "").Body.String(); got != "data" {
		t.Fatalf("moved content: %q", got)
	}
	if got := call(s, http.MethodPost, moveURL, `{"from":"first","to":"first/inside"}`).Code; got != 400 {
		t.Fatalf("move into self: %d", got)
	}
	if got := call(s, http.MethodPost, moveURL, `{"from":"second/renamed.txt","to":"../outside"}`).Code; got != 400 {
		t.Fatalf("move outside root: %d", got)
	}
	if got := call(s, http.MethodPost, moveURL, `{"from":"second/renamed.txt","to":"first"}`).Code; got != 409 {
		t.Fatalf("move overwrite guard: %d", got)
	}
	storage := call(s, http.MethodGet, "/api/v1/storage?volume=internal", "")
	var info StorageInfo
	if storage.Code != 200 || json.Unmarshal(storage.Body.Bytes(), &info) != nil || info.ID != "internal" || info.Total == 0 || info.Free == 0 {
		t.Fatalf("storage: %d, %+v", storage.Code, info)
	}
	if got := call(s, http.MethodPost, "/api/v1/eject?volume=internal", "").Code; got != 400 {
		t.Fatalf("eject internal: %d", got)
	}
	if got := call(s, http.MethodPost, "/api/v1/eject?volume=USB1", "").Code; got != 400 {
		t.Fatalf("eject unmounted USB: %d", got)
	}
}
