// Command postern-relay is the Postern push relay: Hubs register once,
// then hand it content-free "device X has news" messages, which it forwards to
// Apple (APNs) and Google (FCM). See docs/relay.md.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"text/tabwriter"
	"time"

	"postern/relay/internal/apns"
	"postern/relay/internal/config"
	"postern/relay/internal/fcm"
	"postern/relay/internal/push"
	"postern/relay/internal/server"
	"postern/relay/internal/store"
)

// version is set at build time: -ldflags "-X main.version=1.2.3".
var version = "dev"

const usage = `Postern push relay

Usage:
  postern-relay [serve]           Run the relay (default)
  postern-relay check             Validate configuration and credentials, then exit
  postern-relay hubs list         List registered Hubs
  postern-relay hubs disable ID   Reject pushes from a Hub
  postern-relay hubs enable ID    Accept pushes from a Hub again
  postern-relay hubs delete ID    Remove a Hub (it must register again)
  postern-relay version           Print the version

Configuration is read from environment variables (see docs/relay.md):
  RELAY_LISTEN, RELAY_DATA_DIR, RELAY_REGISTRATION, RELAY_MAX_PUSH_PER_MINUTE,
  RELAY_MAX_REGISTER_PER_HOUR, RELAY_TRUST_PROXY, RELAY_CLIENT_IP_HEADER, RELAY_LOG_LEVEL,
  RELAY_LOG_FORMAT,
  APNS_KEY_FILE, APNS_KEY_ID, APNS_TEAM_ID, APNS_TOPIC, APNS_SANDBOX,
  FCM_CREDENTIALS_FILE, FCM_PROJECT_ID
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	cmd := "serve"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "version", "--version":
		fmt.Println("postern-relay", version)
		return nil
	case "help", "-h", "--help":
		fmt.Print(usage)
		return nil
	}
	cfg, err := config.Load(nil)
	if err != nil {
		return err
	}
	log := newLogger(cfg)
	switch cmd {
	case "serve":
		if len(args) > 0 {
			return fmt.Errorf("unexpected arguments: %v", args)
		}
		return serve(ctx, cfg, log)
	case "check":
		return check(ctx, cfg)
	case "hubs":
		return hubs(ctx, cfg, args)
	default:
		return fmt.Errorf("unknown command %q (run 'postern-relay help')", cmd)
	}
}

func newLogger(cfg *config.Config) *slog.Logger {
	var level slog.Level
	switch cfg.LogLevel {
	case "debug":
		level = slog.LevelDebug
	case "warn", "warning":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	default:
		level = slog.LevelInfo
	}
	opts := &slog.HandlerOptions{Level: level}
	if cfg.LogFormat == "text" {
		return slog.New(slog.NewTextHandler(os.Stderr, opts))
	}
	return slog.New(slog.NewJSONHandler(os.Stderr, opts))
}

// senders builds the configured provider clients.
func senders(cfg *config.Config) (map[string]push.Sender, error) {
	out := map[string]push.Sender{}
	if cfg.APNsEnabled() {
		ac, err := apns.LoadConfig(cfg.APNs.KeyFile, cfg.APNs.KeyID, cfg.APNs.TeamID, cfg.APNs.Topic, cfg.APNs.Sandbox)
		if err != nil {
			return nil, err
		}
		c, err := apns.New(ac)
		if err != nil {
			return nil, err
		}
		out[push.PlatformIOS] = c
	}
	if cfg.FCMEnabled() {
		creds, err := fcm.LoadCredentials(cfg.FCM.CredentialsFile)
		if err != nil {
			return nil, err
		}
		c, err := fcm.New(fcm.Config{Credentials: creds, ProjectID: cfg.FCM.ProjectID})
		if err != nil {
			return nil, err
		}
		out[push.PlatformAndroid] = c
	}
	return out, nil
}

func serve(ctx context.Context, cfg *config.Config, log *slog.Logger) error {
	snd, err := senders(cfg)
	if err != nil {
		return err
	}
	st, err := store.Open(ctx, cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()

	apnsHost := ""
	if c, ok := snd[push.PlatformIOS].(*apns.Client); ok {
		apnsHost = c.Host()
	}
	fcmProject := ""
	if c, ok := snd[push.PlatformAndroid].(*fcm.Client); ok {
		fcmProject = c.ProjectID()
	}
	log.Info("starting", "version", version, "listen", cfg.Listen, "registration", cfg.Registration,
		"apns", apnsHost, "fcmProject", fcmProject, "maxPushPerMinute", cfg.MaxPushPerMinute)
	if len(snd) == 0 {
		log.Warn("neither APNs nor FCM is configured: every push will fail with platform_not_configured")
	}

	srv := server.New(server.Options{
		Store:              st,
		Log:                log,
		Senders:            snd,
		RegistrationOpen:   cfg.Registration == "open",
		MaxPushPerMinute:   cfg.MaxPushPerMinute,
		MaxRegisterPerHour: cfg.MaxRegisterPerHour,
		TrustProxy:         cfg.TrustProxy,
		ClientIPHeader:     cfg.ClientIPHeader,
		Version:            version,
	})
	bgCtx, cancelBG := context.WithCancel(context.Background())
	bgDone := make(chan struct{})
	go func() { srv.Run(bgCtx); close(bgDone) }()

	httpSrv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      90 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	errc := make(chan error, 1)
	go func() {
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errc <- err
		}
	}()
	var runErr error
	select {
	case <-ctx.Done():
	case runErr = <-errc:
	}
	log.Info("shutting down")
	shCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shCtx)
	cancelBG()
	<-bgDone
	return runErr
}

// check validates the configuration, loads keys and (for FCM) fetches an
// access token, so operators can test credentials without sending a push.
func check(ctx context.Context, cfg *config.Config) error {
	snd, err := senders(cfg)
	if err != nil {
		return err
	}
	fmt.Println("configuration: ok")
	if c, ok := snd[push.PlatformIOS].(*apns.Client); ok {
		fmt.Printf("apns: key loaded, host %s, topic %s\n", c.Host(), cfg.APNs.Topic)
	} else {
		fmt.Println("apns: not configured")
	}
	if c, ok := snd[push.PlatformAndroid].(*fcm.Client); ok {
		tctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		if _, err := c.AccessToken(tctx, ""); err != nil {
			return fmt.Errorf("fcm: %w", err)
		}
		fmt.Printf("fcm: access token obtained for project %s\n", c.ProjectID())
	} else {
		fmt.Println("fcm: not configured")
	}
	st, err := store.Open(ctx, cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()
	list, err := st.List(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("store: %s/relay.db, %d hubs registered\n", cfg.DataDir, len(list))
	return nil
}

func hubs(ctx context.Context, cfg *config.Config, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: postern-relay hubs list|disable ID|enable ID|delete ID")
	}
	st, err := store.Open(ctx, cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()
	sub, rest := args[0], args[1:]
	if sub == "list" {
		list, err := st.List(ctx)
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tNAME\tVERSION\tCREATED\tLAST PUSH\tPUSHES\tSTATUS")
		for _, h := range list {
			last := "-"
			if !h.LastPushAt.IsZero() {
				last = h.LastPushAt.Format(time.RFC3339)
			}
			status := "active"
			if h.Disabled {
				status = "disabled"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%d\t%s\n", h.ID, h.Name, h.Version,
				h.CreatedAt.Format(time.RFC3339), last, h.Pushes, status)
		}
		return tw.Flush()
	}
	if len(rest) != 1 {
		return fmt.Errorf("usage: postern-relay hubs %s ID", sub)
	}
	id := rest[0]
	switch sub {
	case "disable":
		err = st.SetDisabled(ctx, id, true)
	case "enable":
		err = st.SetDisabled(ctx, id, false)
	case "delete":
		err = st.Delete(ctx, id)
	default:
		return fmt.Errorf("unknown hubs command %q", sub)
	}
	if err != nil {
		return err
	}
	fmt.Printf("%s: %sd\n", id, sub)
	return nil
}
