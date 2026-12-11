// netbench isolates HTTP transport from storage by discarding uploads and
// generating downloads from a small, reusable memory buffer.
package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"time"
)

const maxTransfer = 512 << 20

func main() {
	listen := flag.String("listen", "192.168.50.1:8081", "address for the temporary benchmark server")
	flag.Parse()
	data := make([]byte, 256<<10)
	for i := range data {
		data[i] = byte(i*131 + 17)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /download", func(w http.ResponseWriter, r *http.Request) {
		size, err := strconv.ParseInt(r.URL.Query().Get("size"), 10, 64)
		if err != nil || size < 1 || size > maxTransfer {
			http.Error(w, "invalid size", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		for size > 0 {
			n := int64(len(data))
			if size < n {
				n = size
			}
			if _, err := w.Write(data[:n]); err != nil {
				return
			}
			size -= n
		}
	})
	mux.HandleFunc("PUT /upload", func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength < 1 || r.ContentLength > maxTransfer {
			http.Error(w, "invalid Content-Length", http.StatusBadRequest)
			return
		}
		n, err := io.Copy(io.Discard, io.LimitReader(r.Body, maxTransfer+1))
		if err != nil || n != r.ContentLength {
			http.Error(w, fmt.Sprintf("incomplete upload: %d bytes: %v", n, err), http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	server := &http.Server{
		Addr:              *listen,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("temporary network benchmark listening on %s", *listen)
	log.Fatal(server.ListenAndServe())
}
