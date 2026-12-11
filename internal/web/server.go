package web

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed static/*
var assets embed.FS

var usbName = regexp.MustCompile(`^USB[1-9][0-9]*$`)

type Server struct {
	dataRoot string
	usbRoot  string
	static   http.Handler
	mu       sync.Mutex
}

type Volume struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Entry struct {
	Name     string    `json:"name"`
	Dir      bool      `json:"dir"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
}

type StorageInfo struct {
	ID    string `json:"id"`
	Total uint64 `json:"total"`
	Free  uint64 `json:"free"`
}

func New(dataRoot, usbRoot string) (*Server, error) {
	if !path.IsAbs(dataRoot) || !path.IsAbs(usbRoot) {
		return nil, fmt.Errorf("storage roots must be absolute")
	}
	staticFS, err := fs.Sub(assets, "static")
	if err != nil {
		return nil, err
	}
	return &Server{dataRoot: dataRoot, usbRoot: usbRoot, static: http.FileServerFS(staticFS)}, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	if !allowedHost(r.Host) {
		http.Error(w, "Unknown host", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
			http.Error(w, "Cross-origin request denied", http.StatusForbidden)
			return
		}
	}
	switch r.URL.Path {
	case "/api/v1/volumes":
		if r.Method != http.MethodGet {
			methodNotAllowed(w)
			return
		}
		s.volumes(w)
	case "/api/v1/files":
		s.files(w, r)
	case "/api/v1/content":
		s.content(w, r)
	case "/api/v1/preview":
		if r.Method != http.MethodGet {
			methodNotAllowed(w)
			return
		}
		s.preview(w, r)
	case "/api/v1/storage":
		if r.Method != http.MethodGet {
			methodNotAllowed(w)
			return
		}
		s.storage(w, r)
	case "/api/v1/eject":
		if r.Method != http.MethodPost {
			methodNotAllowed(w)
			return
		}
		s.eject(w, r)
	case "/api/v1/move":
		if r.Method != http.MethodPost {
			methodNotAllowed(w)
			return
		}
		s.move(w, r)
	case "/api/v1/directories":
		if r.Method != http.MethodPost {
			methodNotAllowed(w)
			return
		}
		s.mkdir(w, r)
	default:
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			methodNotAllowed(w)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/vendor/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		s.static.ServeHTTP(w, r)
	}
}

func allowedHost(host string) bool {
	name, _, found := strings.Cut(host, ":")
	if !found {
		name = host
	}
	return name == "192.168.50.1" || name == "localhost" || name == "127.0.0.1"
}

func methodNotAllowed(w http.ResponseWriter) {
	http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
}

func cleanPath(raw string) (string, error) {
	if raw == "" {
		return ".", nil
	}
	if strings.ContainsRune(raw, 0) || strings.HasPrefix(raw, "/") {
		return "", fmt.Errorf("invalid path")
	}
	name := path.Clean(raw)
	if name == ".." || strings.HasPrefix(name, "../") {
		return "", fmt.Errorf("path escapes volume")
	}
	return name, nil
}

func (s *Server) volumeDir(id string) (string, error) {
	var dir string
	switch {
	case id == "internal":
		dir = s.dataRoot
	case usbName.MatchString(id):
		dir = path.Join(s.usbRoot, id)
		if !isMount(s.usbRoot, dir) {
			return "", fmt.Errorf("USB volume is disconnected")
		}
	default:
		return "", fmt.Errorf("unknown volume")
	}
	return dir, nil
}

func (s *Server) openVolume(r *http.Request) (*os.Root, string, error) {
	id := r.URL.Query().Get("volume")
	dir, err := s.volumeDir(id)
	if err != nil {
		return nil, "", err
	}
	root, err := os.OpenRoot(dir)
	return root, id, err
}

func isMount(parent, child string) bool {
	a, err := os.Stat(parent)
	if err != nil {
		return false
	}
	b, err := os.Lstat(child)
	if err != nil || !b.IsDir() {
		return false
	}
	pa, okA := a.Sys().(*syscall.Stat_t)
	ch, okB := b.Sys().(*syscall.Stat_t)
	return okA && okB && pa.Dev != ch.Dev
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(value)
}

func (s *Server) volumes(w http.ResponseWriter) {
	list := []Volume{{ID: "internal", Name: "Память Radxa"}}
	entries, err := os.ReadDir(s.usbRoot)
	if err == nil {
		for _, e := range entries {
			if usbName.MatchString(e.Name()) && isMount(s.usbRoot, path.Join(s.usbRoot, e.Name())) {
				list = append(list, Volume{ID: e.Name(), Name: e.Name()})
			}
		}
	}
	writeJSON(w, list)
}

func requestPath(r *http.Request) (string, error) { return cleanPath(r.URL.Query().Get("path")) }

func (s *Server) files(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodDelete {
		methodNotAllowed(w)
		return
	}
	root, _, err := s.openVolume(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	defer root.Close()
	name, err := requestPath(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if r.Method == http.MethodDelete {
		if name == "." {
			http.Error(w, "cannot delete volume root", http.StatusBadRequest)
			return
		}
		if err := root.Remove(name); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	f, err := root.Open(name)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !info.IsDir() {
		http.Error(w, "not a directory", http.StatusBadRequest)
		return
	}
	items, err := f.ReadDir(-1)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	list := make([]Entry, 0, len(items))
	for _, item := range items {
		if strings.HasPrefix(item.Name(), ".radxa-web-upload-") {
			continue
		}
		info, err := item.Info()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		list = append(list, Entry{Name: item.Name(), Dir: info.IsDir(), Size: info.Size(), Modified: info.ModTime()})
	}
	writeJSON(w, list)
}

func (s *Server) content(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPut {
		methodNotAllowed(w)
		return
	}
	if r.Method != http.MethodPut {
		s.serveFile(w, r, false)
		return
	}
	root, _, err := s.openVolume(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	defer root.Close()
	name, err := requestPath(r)
	if err != nil || name == "." {
		http.Error(w, "invalid file path", http.StatusBadRequest)
		return
	}
	if r.ContentLength < 0 {
		http.Error(w, "Content-Length required", http.StatusLengthRequired)
		return
	}
	if r.ContentLength == 0 { /* Empty files are valid. */
	}
	tmp := path.Join(path.Dir(name), fmt.Sprintf(".radxa-web-upload-%d", time.Now().UnixNano()))
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	defer root.Remove(tmp)
	n, copyErr := io.Copy(f, r.Body)
	if copyErr == nil && n != r.ContentLength {
		copyErr = io.ErrUnexpectedEOF
	}
	if copyErr == nil {
		copyErr = f.Sync()
	}
	closeErr := f.Close()
	if copyErr == nil {
		copyErr = closeErr
	}
	if copyErr != nil {
		http.Error(w, copyErr.Error(), http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.URL.Query().Get("overwrite") != "true" {
		_, err = root.Lstat(name)
		if err == nil {
			http.Error(w, "file already exists", http.StatusConflict)
			return
		}
		if !errors.Is(err, os.ErrNotExist) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	if err := root.Rename(tmp, name); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{"size": n})
}

func (s *Server) preview(w http.ResponseWriter, r *http.Request) {
	s.serveFile(w, r, true)
}

func (s *Server) serveFile(w http.ResponseWriter, r *http.Request, preview bool) {
	root, _, err := s.openVolume(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	defer root.Close()
	name, err := requestPath(r)
	if err != nil || name == "." {
		http.Error(w, "invalid file path", http.StatusBadRequest)
		return
	}
	f, err := root.Open(name)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.Error(w, "not a regular file", http.StatusBadRequest)
		return
	}
	if preview {
		var sample [512]byte
		n, readErr := f.Read(sample[:])
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			http.Error(w, readErr.Error(), http.StatusInternalServerError)
			return
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		mediaType := http.DetectContentType(sample[:n])
		switch mediaType {
		case "image/jpeg", "image/png", "image/gif", "image/webp":
			w.Header().Set("Content-Type", mediaType)
		default:
			http.Error(w, "preview is unavailable for this file", http.StatusUnsupportedMediaType)
			return
		}
		w.Header().Set("Content-Disposition", "inline")
	} else {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(name)}))
	}
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

func (s *Server) storage(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("volume")
	dir, err := s.volumeDir(id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	f, err := os.Open(dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	defer f.Close()
	var stat syscall.Statfs_t
	if err := syscall.Fstatfs(int(f.Fd()), &stat); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, StorageInfo{
		ID:    id,
		Total: stat.Blocks * uint64(stat.Bsize),
		Free:  stat.Bavail * uint64(stat.Bsize),
	})
}

func (s *Server) eject(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("volume")
	if !usbName.MatchString(id) {
		http.Error(w, "only USB volumes can be ejected", http.StatusBadRequest)
		return
	}
	dir, err := s.volumeDir(id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := syscall.Unmount(dir, 0); err != nil {
		if errors.Is(err, syscall.EBUSY) {
			http.Error(w, "USB volume is busy", http.StatusConflict)
		} else {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type moveRequest struct {
	From string `json:"from"`
	To   string `json:"to"`
}

func (s *Server) move(w http.ResponseWriter, r *http.Request) {
	var action moveRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&action); err != nil {
		http.Error(w, "invalid move request", http.StatusBadRequest)
		return
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		http.Error(w, "invalid move request", http.StatusBadRequest)
		return
	}
	from, fromErr := cleanPath(action.From)
	to, toErr := cleanPath(action.To)
	if fromErr != nil || toErr != nil || from == "." || to == "." {
		http.Error(w, "invalid move path", http.StatusBadRequest)
		return
	}
	root, _, err := s.openVolume(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	defer root.Close()
	s.mu.Lock()
	defer s.mu.Unlock()
	source, err := root.Lstat(from)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if from == to {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if source.IsDir() && strings.HasPrefix(to, from+"/") {
		http.Error(w, "cannot move a folder inside itself", http.StatusBadRequest)
		return
	}
	if _, err := root.Lstat(to); err == nil {
		http.Error(w, "destination already exists", http.StatusConflict)
		return
	} else if !errors.Is(err, os.ErrNotExist) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	parent, err := root.Open(path.Dir(to))
	if err != nil {
		http.Error(w, "destination folder does not exist", http.StatusBadRequest)
		return
	}
	parentInfo, statErr := parent.Stat()
	parent.Close()
	if statErr != nil || !parentInfo.IsDir() {
		http.Error(w, "destination is not a folder", http.StatusBadRequest)
		return
	}
	if err := root.Rename(from, to); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) mkdir(w http.ResponseWriter, r *http.Request) {
	root, _, err := s.openVolume(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	defer root.Close()
	name, err := requestPath(r)
	if err != nil || name == "." {
		http.Error(w, "invalid directory path", http.StatusBadRequest)
		return
	}
	if err := root.MkdirAll(name, 0755); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusCreated)
}
