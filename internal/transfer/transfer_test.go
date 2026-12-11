package transfer

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestOperations(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	call := func(req Request, data string) (Response, string) {
		t.Helper()
		var in, out bytes.Buffer
		WriteJSON(&in, req)
		in.WriteString(data)
		if err := Serve(root, &in, &out); err != nil {
			t.Fatal(err)
		}
		r := bufio.NewReader(&out)
		var res Response
		if err := ReadJSON(r, &res); err != nil {
			t.Fatal(err)
		}
		var body bytes.Buffer
		body.ReadFrom(r)
		return res, body.String()
	}
	check := func(req Request, data string) {
		t.Helper()
		r, _ := call(req, data)
		if r.Error != "" {
			t.Fatal(r.Error)
		}
	}
	check(Request{Op: "mkdir", Path: "a/b"}, "")
	check(Request{Op: "upload", Path: "a/b/file", Size: 3}, "abc")
	r, b := call(Request{Op: "download", Path: "a/b/file"}, "")
	if r.Error != "" || b != "abc" {
		t.Fatalf("%+v %q", r, b)
	}
	r, _ = call(Request{Op: "upload", Path: "a/b/file", Size: 3}, "xyz")
	if r.Error == "" {
		t.Fatal("overwrite allowed")
	}
	r, _ = call(Request{Op: "upload", Path: "a/b/file", Size: 5, Overwrite: true}, "x")
	if r.Error == "" {
		t.Fatal("short upload accepted")
	}
	_, b = call(Request{Op: "download", Path: "a/b/file"}, "")
	if b != "abc" {
		t.Fatal("original damaged")
	}
	check(Request{Op: "upload", Path: "a/b/file", Size: 3, Overwrite: true}, "xyz")
	r, _ = call(Request{Op: "list", Path: "a/b"}, "")
	if len(r.Entries) != 1 {
		t.Fatalf("temporary file leaked: %+v", r)
	}
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "secret"), []byte("secret"), 0600)
	os.Symlink(outside, filepath.Join(dir, "escape"))
	for _, p := range []string{"../secret", "/etc/passwd", "escape/secret"} {
		r, _ = call(Request{Op: "download", Path: p}, "")
		if r.Error == "" {
			t.Fatalf("escape allowed: %s", p)
		}
	}
	r, _ = call(Request{Op: "remove", Path: "a"}, "")
	if r.Error == "" {
		t.Fatal("removed nonempty directory")
	}
	check(Request{Op: "remove", Path: "a/b/file"}, "")
	check(Request{Op: "remove", Path: "a/b"}, "")
	r, _ = call(Request{Op: "remove", Path: "."}, "")
	if r.Error == "" {
		t.Fatal("removed root")
	}
}

func TestResolvePath(t *testing.T) {
	for _, tc := range []struct {
		root, input, want string
		invalid           bool
	}{
		{"/mnt/phone", "Internal shared storage/a.jpg", "Internal shared storage/a.jpg", false},
		{"/mnt/phone", "/mnt/phone/Internal shared storage/a.jpg", "Internal shared storage/a.jpg", false},
		{"/mnt/phone/", "/mnt/phone", ".", false},
		{"/", "/mnt/usb/file.bin", "mnt/usb/file.bin", false},
		{"/", "/", ".", false},
		{"/srv/radxa-files", "/srv/radxa-files/a", "a", false},
		{"/mnt/phone", "/mnt/phone-other/a", "", true},
		{"/mnt/phone", "/mnt/phone/../secret", "", true},
		{"/mnt/phone", "../secret", "", true},
		{"relative", "file", "", true},
		{"/mnt/phone", "bad\x00path", "", true},
	} {
		got, err := ResolvePath(tc.root, tc.input)
		if (err != nil) != tc.invalid || (!tc.invalid && got != tc.want) {
			t.Errorf("ResolvePath(%q,%q) = %q, %v", tc.root, tc.input, got, err)
		}
	}
}
