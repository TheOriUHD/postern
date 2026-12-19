// Command postern-plus is the Postern+ service: the customer portal's API,
// accounts, the OIDC provider for hosted Hubs, plans and billing, Hub
// provisioning and email (docs/dev/plus/ARCHITECTURE.md).
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"postern/hub/internal/envfile"
	"postern/hub/internal/plus"
	"postern/hub/internal/version"
)

const usage = `Postern+ service

Usage:
  postern-plus serve                       Run the service (default)
  postern-plus operator add EMAIL          Let an account use the operator console
  postern-plus operator remove EMAIL       Take it away again
  postern-plus access-code add [--code C] [--note N] [--uses N] [--expires 2027-01-31]
                                           Create a sign-up code (single-use unless --uses)
  postern-plus access-code list            All codes with their uses
  postern-plus access-code revoke CODE     Stop a code working (accounts stay)
  postern-plus doctor                      Check the configuration and the server
  postern-plus version                     Print the version

Configuration comes from POSTERN_PLUS_* environment variables
(deploy/plus/plus.env.example); --env-file FILE loads them from a file first.
`

func main() {
	args := os.Args[1:]
	if len(args) >= 2 && args[0] == "--env-file" {
		if _, err := envfile.Load(args[1]); err != nil {
			fail(err)
		}
		args = args[2:]
	}
	cmd := "serve"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "serve":
		serve()
	case "operator":
		operator(args)
	case "access-code", "beta-code":
		betaCode(args)
	case "doctor":
		os.Exit(plus.Doctor(os.Stdout))
	case "version":
		fmt.Println("postern-plus", version.Version)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "postern-plus:", err)
	os.Exit(1)
}

func open() (*plus.Service, context.Context) {
	cfg, err := plus.LoadConfig()
	if err != nil {
		fail(err)
	}
	ctx := context.Background()
	s, err := plus.New(ctx, cfg, plus.Options{})
	if err != nil {
		fail(err)
	}
	return s, ctx
}

func serve() {
	s, _ := open()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := s.Run(ctx)
	_ = s.Close()
	if err != nil {
		fail(err)
	}
}

func operator(args []string) {
	if len(args) != 2 || (args[0] != "add" && args[0] != "remove") {
		fmt.Fprint(os.Stderr, "usage: postern-plus operator add|remove EMAIL\n")
		os.Exit(2)
	}
	s, ctx := open()
	defer s.Close()
	if err := s.SetOperator(ctx, args[1], args[0] == "add"); err != nil {
		fail(err)
	}
	if args[0] == "add" {
		fmt.Println(args[1], "is an operator now. The console needs two-factor authentication on that account.")
	} else {
		fmt.Println(args[1], "is no longer an operator.")
	}
}

func betaCode(args []string) {
	switch {
	case len(args) == 1 && args[0] == "list":
		s, ctx := open()
		defer s.Close()
		codes, err := s.BetaCodes(ctx)
		if err != nil {
			fail(err)
		}
		for _, b := range codes {
			exp := "never expires"
			if b.ExpiresAt != nil {
				exp = "expires " + *b.ExpiresAt
			}
			fmt.Printf("%s\t%d/%d used\t%s\t%s\n", b.Code, b.Uses, b.MaxUses, exp, b.Note)
		}
		return
	case len(args) == 2 && args[0] == "revoke":
		s, ctx := open()
		defer s.Close()
		if err := s.RevokeBetaCode(ctx, args[1]); err != nil {
			fail(err)
		}
		fmt.Println("revoked")
		return
	case len(args) == 0 || args[0] != "add":
		fmt.Fprint(os.Stderr, "usage: postern-plus access-code add [--code C] [--note N] [--uses N] [--expires YYYY-MM-DD] | list | revoke CODE\n")
		os.Exit(2)
	}
	fs := flag.NewFlagSet("access-code add", flag.ExitOnError)
	code := fs.String("code", "", "the code (random when empty)")
	note := fs.String("note", "", "who it's for")
	uses := fs.Int("uses", 1, "how many sign-ups it allows")
	expires := fs.String("expires", "", "last day it works (YYYY-MM-DD)")
	_ = fs.Parse(args[1:])
	var exp *time.Time
	if *expires != "" {
		t, err := time.Parse("2006-01-02", *expires)
		if err != nil {
			fail(fmt.Errorf("--expires: %w", err))
		}
		t = t.Add(24*time.Hour - time.Second)
		exp = &t
	}
	s, ctx := open()
	defer s.Close()
	b, err := s.AddBetaCode(ctx, *code, *note, *uses, exp)
	if err != nil {
		fail(err)
	}
	fmt.Println(b.Code)
}
