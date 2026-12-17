// Command edzet-relay forwards opaque binary messages between Edzet peers.
// This local prototype listens on loopback by default. Use a TLS-terminating
// WebSocket proxy for WSS and keep the cleartext listener private.
package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"edzet/internal/remote/transport"
)

func main() {
	addr := flag.String("listen", "127.0.0.1:8787", "HTTP listen address")
	flag.Parse()
	server := &http.Server{
		Addr:              *addr,
		Handler:           transport.Relay(),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    8 << 10,
	}
	log.Fatal(server.ListenAndServe())
}
