// Command pickarr keeps an eye on the movies and TV shows trending on IMDb
// and recommends the ones worth adding to Radarr or Sonarr: it announces them
// over Telegram, and serves the web UI where they are decided upon.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // Honors TZ in images without a time zone database.

	"golang.org/x/sync/errgroup"

	"github.com/rrvieira/pickarr/internal/config"
	"github.com/rrvieira/pickarr/internal/imdb"
	"github.com/rrvieira/pickarr/internal/media"
	"github.com/rrvieira/pickarr/internal/servarr"
	"github.com/rrvieira/pickarr/internal/server"
	"github.com/rrvieira/pickarr/internal/store"
	"github.com/rrvieira/pickarr/internal/telegram"
	"github.com/rrvieira/pickarr/internal/tmdb"
	"github.com/rrvieira/pickarr/internal/tracker"
	"github.com/rrvieira/pickarr/internal/tvdb"
	"github.com/rrvieira/pickarr/web"
)

const (
	listenAddress   = ":7877"
	requestTimeout  = 30 * time.Second
	shutdownTimeout = 10 * time.Second
)

func main() {
	healthcheck := flag.Bool("healthcheck", false, "check that the running pickarr is healthy and exit")
	flag.Parse()
	if *healthcheck {
		os.Exit(probe())
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := listenAndRun(ctx)
	stop()
	if err != nil {
		fmt.Fprintf(os.Stderr, "pickarr: %v\n", err)
		os.Exit(1)
	}
}

func listenAndRun(ctx context.Context) error {
	ln, err := net.Listen("tcp", listenAddress)
	if err != nil {
		return err
	}
	return run(ctx, os.Getenv, os.Stdout, ln, http.DefaultTransport, web.Assets())
}

// probe asks the pickarr running on this host for its health and returns the
// process exit code. The image has no shell or curl, so the binary does its
// own container health check.
func probe() int {
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://127.0.0.1" + listenAddress + "/api/health")
	if err != nil {
		return 1
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

// run runs pickarr until ctx is done. It reads its configuration with getenv,
// logs to stdout, serves on ln, which it closes, the web UI in assets, and
// sends every outgoing request through transport.
func run(ctx context.Context, getenv func(string) string, stdout io.Writer, ln net.Listener, transport http.RoundTripper, assets fs.FS) error {
	defer ln.Close()

	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}

	logger := slog.New(slog.NewTextHandler(stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	logger.Info("pickarr is booting")
	for _, w := range cfg.Warnings {
		logger.Warn(w)
	}

	db, err := store.Open(ctx, cfg.DatabasePath)
	if err != nil {
		return err
	}
	defer func() {
		if err := db.Close(); err != nil {
			logger.Error("closing database", "error", err)
		}
	}()

	hc := &http.Client{Timeout: requestTimeout, Transport: transport}
	radarr := servarr.NewRadarr(cfg.Radarr, hc)
	sonarr := servarr.NewSonarr(cfg.Sonarr, tvdb.New(hc), hc)
	tmdbClient := tmdb.New(cfg.TMDbAPIKey, cfg.WatchRegion, hc)

	t := &tracker.Tracker{
		Popular:  imdb.New(hc),
		Details:  tmdbClient,
		Store:    db,
		Notifier: telegram.New(cfg.TelegramToken, cfg.TelegramChatID, cfg.ActionAddress, hc),
		Categories: []tracker.Category{
			{Kind: media.Movie, Library: radarr, Requirements: cfg.Movies},
			{Kind: media.TVShow, Library: sonarr, Requirements: cfg.TVShows},
		},
		Schedule:      cfg.RefreshTimes,
		RetryInterval: cfg.RetryInterval,
		Logger:        logger,
	}

	handler, err := server.New(server.Services{
		Libraries:       map[media.Kind]server.Adder{media.Movie: radarr, media.TVShow: sonarr},
		Recommendations: db,
		Tracker:         t,
		Streaming:       tmdbClient,
	}, assets, logger)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		logger.Info("listening", "address", ln.Addr())
		if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	})
	g.Go(func() error {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	})
	g.Go(func() error {
		return t.Run(ctx)
	})

	if err := g.Wait(); !errors.Is(err, context.Canceled) {
		return err
	}
	logger.Info("pickarr stopped")
	return nil
}
