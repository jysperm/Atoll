// Command atoll runs an Atoll instance.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // so that TZ works on servers without time zone data

	"golang.org/x/crypto/acme/autocert"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/config"
	"github.com/jysperm/Atoll/internal/server"
	"github.com/jysperm/Atoll/internal/wire"
	"github.com/jysperm/Atoll/web"
)

const usage = `Atoll runs your own instance of a decentralized social network.

Usage:
  atoll [serve] [flags]   run the instance
  atoll setup-link        print a one-time link for registering a passkey
  atoll rotate-key        start signing with a new key
  atoll licenses [--list] print third-party license notices or a one-line summary per dependency
  atoll version

Flags (each can also be set through the environment):
  --domain        ATOLL_DOMAIN        the domain this instance is, such as alice.example (required)
  --data          ATOLL_DATA          directory for the database, media and certificates (default "data")
  --seeds         ATOLL_SEEDS         instances to find others through when discovery is on, in addition to the
                                      people you know, separated by commas (default "atoll.land")
  --listen        ATOLL_LISTEN        serve plain HTTP on this address, behind a reverse proxy that handles HTTPS.
                                      Without it the instance serves HTTPS on :443 and gets its own certificate.
  --profile-path  ATOLL_PROFILE_PATH  path for the owner's profile page, such as /profile (default "/").
                                      When set to another path, "/" answers 404 so another website can use it.

For development and testing, never on the internet:
  --debug-localhost  ATOLL_DEBUG_LOCALHOST  plain HTTP, a domain such as localhost:8081, and
                                            instances on this machine talking to each other
  --debug-no-auth    ATOLL_DEBUG_NO_AUTH    anyone can sign in as the owner without a passkey;
                                            only with --debug-localhost
`

func main() {
	command := "serve"
	args := os.Args[1:]
	if len(args) > 0 && len(args[0]) > 0 && args[0][0] != '-' {
		command, args = args[0], args[1:]
	}

	if command == "licenses" {
		flags := flag.NewFlagSet("atoll licenses", flag.ExitOnError)
		list := flags.Bool("list", false, "show one line per dependency")
		flags.Parse(args)
		if flags.NArg() != 0 {
			flags.Usage()
			os.Exit(2)
		}
		if err := printLicenses(os.Stdout, *list); err != nil {
			fmt.Fprintf(os.Stderr, "atoll: %v\n", err)
			os.Exit(1)
		}
		return
	}

	cfg := &config.Config{}
	flags := flag.NewFlagSet("atoll", flag.ExitOnError)
	flags.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	flags.StringVar(&cfg.Domain, "domain", os.Getenv("ATOLL_DOMAIN"), "")
	flags.StringVar(&cfg.DataDir, "data", os.Getenv("ATOLL_DATA"), "")
	flags.StringVar(&cfg.Listen, "listen", os.Getenv("ATOLL_LISTEN"), "")
	flags.StringVar(&cfg.ProfilePath, "profile-path", os.Getenv("ATOLL_PROFILE_PATH"), "")
	flags.BoolVar(&cfg.DebugLocalhost, "debug-localhost", os.Getenv("ATOLL_DEBUG_LOCALHOST") != "", "")
	flags.BoolVar(&cfg.DebugNoAuth, "debug-no-auth", os.Getenv("ATOLL_DEBUG_NO_AUTH") != "", "")
	seeds, seedsSet := os.LookupEnv("ATOLL_SEEDS")
	flags.Func("seeds", "", func(v string) error { seeds, seedsSet = v, true; return nil })
	flags.DurationVar(&cfg.PollInterval, "poll", 0, "")
	flags.Parse(args)
	if !seedsSet && !cfg.DebugLocalhost {
		seeds = "atoll.land"
	}
	cfg.Seeds = strings.FieldsFunc(seeds, func(r rune) bool { return r == ',' || r == ' ' })

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if cfg.DebugLocalhost {
		log = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}

	switch command {
	case "version":
		fmt.Printf("atoll %s, protocol %d\n", strings.TrimPrefix(app.BuildVersion(), "v"), wire.Version)
		return
	case "help":
		fmt.Print(usage)
		return
	case "serve", "setup-link", "rotate-key":
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", command, usage)
		os.Exit(2)
	}

	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(os.Stderr, "atoll: %v\n", err)
		os.Exit(2)
	}
	if err := run(command, cfg, log); err != nil {
		log.Error("atoll stopped", "error", err)
		os.Exit(1)
	}
}

func run(command string, cfg *config.Config, log *slog.Logger) error {
	a, err := app.Open(cfg, app.Options{Logger: log})
	if err != nil {
		return err
	}
	defer a.Close()
	srv, err := server.New(a, web.Files(), log)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch command {
	case "setup-link":
		link, err := srv.NewSetupURL(ctx)
		if err != nil {
			return err
		}
		fmt.Println(link)
		return nil
	case "rotate-key":
		if err := a.RotateKey(ctx); err != nil {
			return err
		}
		fmt.Println("Signing with a new key. The previous key stays published for a day; a running instance switches within the hour.")
		return nil
	}

	if link, err := srv.SetupURL(ctx); err != nil {
		return err
	} else if link != "" {
		log.Info("no passkey registered yet; open this link to set up the instance", "url", link)
	}

	go a.Run(ctx)
	return serve(ctx, cfg, srv.Handler(), log)
}

func serve(ctx context.Context, cfg *config.Config, handler http.Handler, log *slog.Logger) error {
	newServer := func(addr string, h http.Handler) *http.Server {
		return &http.Server{
			Addr:              addr,
			Handler:           h,
			ReadHeaderTimeout: 10 * time.Second,
			// Generous, for media uploads and downloads on slow connections.
			ReadTimeout:  10 * time.Minute,
			WriteTimeout: 10 * time.Minute,
			IdleTimeout:  2 * time.Minute,
		}
	}

	var servers []*http.Server
	errs := make(chan error, 2)
	if cfg.Listen != "" {
		s := newServer(cfg.Listen, handler)
		servers = append(servers, s)
		go func() { errs <- s.ListenAndServe() }()
		log.Info("serving", "domain", cfg.Domain, "listen", cfg.Listen)
	} else {
		certs := &autocert.Manager{
			Prompt:     autocert.AcceptTOS,
			HostPolicy: autocert.HostWhitelist(cfg.Domain),
			Cache:      autocert.DirCache(filepath.Join(cfg.DataDir, "certs")),
		}
		tlsServer := newServer(":443", handler)
		tlsServer.TLSConfig = certs.TLSConfig()
		tlsServer.TLSConfig.MinVersion = tls.VersionTLS12
		// Port 80 answers certificate challenges and sends everyone else to HTTPS.
		plain := newServer(":80", certs.HTTPHandler(nil))
		servers = append(servers, tlsServer, plain)
		go func() { errs <- tlsServer.ListenAndServeTLS("", "") }()
		go func() { errs <- plain.ListenAndServe() }()
		log.Info("serving", "domain", cfg.Domain, "listen", ":443")
	}

	var err error
	select {
	case <-ctx.Done():
	case err = <-errs:
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, s := range servers {
		s.Shutdown(shutdown)
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
