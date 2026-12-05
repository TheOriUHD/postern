// Command devmail runs a local test mail environment for Postern
// development and end-to-end tests, without Docker: an in-memory IMAP server
// (IDLE, MOVE, UIDPLUS, SPECIAL-USE), an SMTP submission server delivering
// to local accounts and an HTTP control API. Accounts you@work.test,
// you@personal.test and you@side.test (password "devpass") are seeded with
// a realistic corpus.
//
//	go run ./cmd/devmail [--imap 127.0.0.1:1143] [--smtp 127.0.0.1:1025]
//	                     [--http 127.0.0.1:1080] [--seed=false] [--trickle 45s]
//
// Everything is kept in memory and served in plaintext: never expose it.
package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"postern/hub/internal/providers/devmail"
)

func main() {
	imapAddr := flag.String("imap", "127.0.0.1:1143", "IMAP listen address")
	smtpAddr := flag.String("smtp", "127.0.0.1:1025", "SMTP listen address")
	httpAddr := flag.String("http", "127.0.0.1:1080", `HTTP control API listen address ("-" disables)`)
	seed := flag.Bool("seed", true, "seed the accounts with the demo corpus")
	perAccount := flag.Int("per-account", 0, "approximate messages per seeded account (default 150; e.g. 25000 for performance work)")
	seedDays := flag.Float64("days", 0, "spread the bulk seed mail over this many days (default 60)")
	trickle := flag.Duration("trickle", 0, "deliver a new message to a random account at this interval (e.g. 45s; 0 = off)")
	verbose := flag.Bool("v", false, "log deliveries and protocol errors")
	flag.Parse()

	for _, a := range []string{*imapAddr, *smtpAddr, *httpAddr} {
		if a == "-" {
			continue
		}
		if host, _, err := net.SplitHostPort(a); err == nil {
			if ip := net.ParseIP(host); host == "" || (ip != nil && !ip.IsLoopback()) {
				fmt.Fprintf(os.Stderr, "devmail: warning: %s is not a loopback address; devmail has no TLS and fixed passwords\n", a)
			}
		}
	}

	var logger *log.Logger
	if *verbose {
		logger = log.New(os.Stderr, "", log.LstdFlags)
	}
	started := time.Now()
	srv, err := devmail.Start(devmail.Options{
		IMAPAddr:       *imapAddr,
		SMTPAddr:       *smtpAddr,
		HTTPAddr:       *httpAddr,
		Seed:           *seed,
		SeedPerAccount: *perAccount,
		SeedDays:       *seedDays,
		Trickle:        *trickle,
		Logger:         logger,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Print(srv.Banner())
	fmt.Printf("\n  Ready in %s. Press Ctrl+C to stop.\n\n", time.Since(started).Round(time.Millisecond))

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
	_ = srv.Close()
}
