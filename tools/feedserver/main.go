// Command feedserver serves a directory of update files over HTTP, which is how
// the update path is tested without a public feed: `mygo build` writes
// update-<target>.json and the archive it names, and this serves them where
// KUBELENS_UPDATE_URL points.
//
//	go run ./tools/feedserver -dir build/feed -addr 127.0.0.1:18080
//
// It is a test tool, not part of the app: the app never serves anything.
package main

import (
	"flag"
	"log"
	"net/http"
	"time"
)

func main() {
	dir := flag.String("dir", "build/feed", "directory of update files to serve")
	addr := flag.String("addr", "127.0.0.1:18080", "address to listen on")
	flag.Parse()

	server := &http.Server{
		Addr:              *addr,
		Handler:           http.FileServer(http.Dir(*dir)),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("serving %s on http://%s", *dir, *addr)
	log.Fatal(server.ListenAndServe())
}
