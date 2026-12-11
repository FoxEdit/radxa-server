package main

import (
	"flag"
	"log"
	"net/http"
	"radxa-files/internal/web"
	"time"
)

func main() {
	listen := flag.String("listen", "192.168.50.1:80", "HTTP listen address")
	dataRoot := flag.String("data-root", "/srv/radxa-files", "internal storage")
	usbRoot := flag.String("usb-root", "/mnt/usb", "USB mount parent")
	flag.Parse()
	handler, err := web.New(*dataRoot, *usbRoot)
	if err != nil {
		log.Fatal(err)
	}
	server := &http.Server{
		Addr:              *listen,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	log.Printf("Radxa Files web listening on %s", *listen)
	log.Fatal(server.ListenAndServe())
}
