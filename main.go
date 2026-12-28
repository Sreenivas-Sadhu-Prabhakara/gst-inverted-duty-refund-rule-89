// Command gst-inverted-duty-refund-rule-89 works out an inverted-duty GST
// refund under rule 89(5) of the CGST Rules: the maximum refund under the
// formula that applies to the claim's dates, the amount actually claimable
// against the credit ledger, the split of the debit by tax head, a working
// Statement 1 and Statement 1A for the RFD-01 pack, and a record of each
// filed claim from filing to money received.
//
// It is one binary using only the Go standard library. It serves a local web
// interface on the loopback address and keeps everything in one JSON file on
// this machine. It makes no outbound network connection.
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

//go:embed web
var webFiles embed.FS

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on; loopback only unless you deliberately change it")
	data := flag.String("data", "./gst-inverted-duty-refund-rule-89-data.json", "path to the local data file")
	flag.Parse()
	if err := run(*addr, *data); err != nil {
		log.Fatalf("gst-inverted-duty-refund-rule-89: %v", err)
	}
}

func run(addr, data string) error {
	store, err := OpenStore(data)
	if err != nil {
		return err
	}
	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		return fmt.Errorf("could not open the embedded interface: %w", err)
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}
	server := &http.Server{
		Handler:           NewServer(store, ui),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	out := log.New(os.Stdout, "", 0)
	out.Printf("GST inverted-duty refund (rule 89(5)) calculator")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	out.Printf("  offline   nothing is sent anywhere; stop with Ctrl-C")
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
