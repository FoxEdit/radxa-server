package transfer

import (
	"bufio"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"syscall"
)

type Request struct {
	Op        string
	Path      string
	Size      int64
	Overwrite bool
}
type Entry struct {
	Name string
	Size int64
	Mode string
}
type Response struct {
	Error   string `json:",omitempty"`
	Size    int64
	Entries []Entry `json:",omitempty"`
}

func ReadJSON(r *bufio.Reader, v any) error {
	// Bound metadata without reading file payload ahead of the shared reader.
	var b []byte
	for {
		line, more, err := r.ReadLine()
		if err != nil {
			return err
		}
		b = append(b, line...)
		if len(b) > 1024*1024 {
			return fmt.Errorf("metadata too large")
		}
		if !more {
			break
		}
	}
	return json.Unmarshal(b, v)
}
func WriteJSON(w io.Writer, v any) error { return json.NewEncoder(w).Encode(v) }
func Clean(p string) (string, error) {
	if strings.ContainsRune(p, 0) || strings.HasPrefix(p, "/") {
		return "", fmt.Errorf("use a relative path inside the storage directory")
	}
	p = path.Clean(p)
	if p == ".." || strings.HasPrefix(p, "../") {
		return "", fmt.Errorf("path escapes storage directory")
	}
	return p, nil
}

// ResolvePath translates an absolute remote path into a path beneath root.
// os.Root on the server also enforces containment when resolving symlinks.
func ResolvePath(root, name string) (string, error) {
	if !path.IsAbs(root) || strings.ContainsRune(root, 0) {
		return "", fmt.Errorf("--root must be an absolute directory on Radxa")
	}
	root = path.Clean(root)
	if path.IsAbs(name) {
		name = path.Clean(name)
		if name == root {
			name = "."
		} else {
			prefix := strings.TrimSuffix(root, "/") + "/"
			if !strings.HasPrefix(name, prefix) {
				return "", fmt.Errorf("path is outside --root %s", root)
			}
			name = strings.TrimPrefix(name, prefix)
		}
	}
	return Clean(name)
}

func Serve(root *os.Root, input io.Reader, output io.Writer) error {
	r := bufio.NewReader(input)
	var req Request
	if err := ReadJSON(r, &req); err != nil {
		return err
	}
	p, err := Clean(req.Path)
	if err != nil {
		return WriteJSON(output, Response{Error: err.Error()})
	}
	response, body, err := execute(root, req, p, r)
	if body != nil {
		defer body.Close()
	}
	if err != nil {
		return WriteJSON(output, Response{Error: err.Error()})
	}
	if err = WriteJSON(output, response); err != nil {
		return err
	}
	if body != nil {
		_, err = io.CopyN(output, body, response.Size)
	}
	return err
}
func execute(root *os.Root, req Request, p string, r io.Reader) (Response, *os.File, error) {
	var res Response
	fail := func(err error) (Response, *os.File, error) { return res, nil, err }
	switch req.Op {
	case "list":
		f, err := root.Open(p)
		if err != nil {
			return fail(err)
		}
		defer f.Close()
		entries, err := f.ReadDir(-1)
		if err != nil {
			return fail(err)
		}
		for _, e := range entries {
			i, err := e.Info()
			if err != nil {
				return fail(err)
			}
			res.Entries = append(res.Entries, Entry{e.Name(), i.Size(), i.Mode().String()})
		}
	case "mkdir":
		return fail(root.MkdirAll(p, 0755))
	case "remove":
		if p == "." {
			return fail(fmt.Errorf("cannot remove storage root"))
		}
		return fail(root.Remove(p))
	case "download":
		f, err := root.Open(p)
		if err != nil {
			return fail(err)
		}
		i, err := f.Stat()
		if err != nil {
			f.Close()
			return fail(err)
		}
		if !i.Mode().IsRegular() {
			f.Close()
			return fail(fmt.Errorf("only regular files can be downloaded"))
		}
		res.Size = i.Size()
		return res, f, nil
	case "upload":
		if req.Size < 0 {
			return fail(fmt.Errorf("invalid file size"))
		}
		if p == "." {
			return fail(fmt.Errorf("specify a destination filename"))
		}
		tmp := path.Join(path.Dir(p), ".radxa-upload-"+rand.Text())
		f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return fail(err)
		}
		defer root.Remove(tmp)
		_, err = io.CopyN(f, r, req.Size)
		if err == nil {
			err = f.Sync()
		}
		closeErr := f.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil {
			return fail(err)
		}
		if req.Overwrite {
			err = root.Rename(tmp, p)
		} else {
			err = root.Link(tmp, p)
			if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EOPNOTSUPP) {
				// FAT/exFAT do not support hard links. Keep the temporary file
				// until it is complete, then rename if the destination is absent.
				_, statErr := root.Lstat(p)
				switch {
				case statErr == nil:
					err = os.ErrExist
				case errors.Is(statErr, os.ErrNotExist):
					err = root.Rename(tmp, p)
				default:
					err = statErr
				}
			}
		}
		if err != nil {
			return fail(err)
		}
		res.Size = req.Size
	default:
		return fail(fmt.Errorf("unknown operation %q", req.Op))
	}
	return res, nil, nil
}
