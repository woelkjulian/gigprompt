package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"teleprompter/internal/config"
	"teleprompter/internal/footswitch"
	"teleprompter/internal/lyrics"
	"teleprompter/internal/navigator"
	"teleprompter/internal/store"
	"teleprompter/internal/web"

	"gopkg.in/natefinch/lumberjack.v2"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	dataDir := flag.String("data", "data", "directory for the database and song files")
	flag.Parse()

	logDir := filepath.Join(*dataDir, "logs")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		slog.Error("create log dir", "err", err)
		os.Exit(1)
	}
	// The log file lives on the data stick, so it survives an SD card swap
	// and ends up in the diagnostics download; stdout goes to journald.
	logFile := &lumberjack.Logger{Filename: filepath.Join(logDir, "prompter.log"), MaxSize: 5, MaxBackups: 4}
	defer logFile.Close()
	log := slog.New(slog.NewTextHandler(io.MultiWriter(os.Stdout, logFile), nil))

	if err := run(*addr, *dataDir, logDir, log); err != nil {
		log.Error("exit", "err", err)
		os.Exit(1)
	}
}

func run(addr, dataDir, logDir string, log *slog.Logger) error {
	if err := os.MkdirAll(filepath.Join(dataDir, "songs"), 0o755); err != nil {
		return err
	}
	st, err := store.Open(filepath.Join(dataDir, "prompter.db"))
	if err != nil {
		return err
	}
	defer st.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load(filepath.Join(dataDir, "config.toml"))
	if err != nil {
		return err
	}

	srv := web.New(st, lyrics.Poppler{}, dataDir, log)
	pedals, err := footswitch.New(cfg.Footswitch, log, validAction, func(action string) {
		if err := runAction(ctx, srv, action); err != nil {
			log.Error("footswitch action failed", "action", action, "err", err)
		}
	})
	if err != nil {
		return err
	}
	go pedals.Run(ctx)
	srv.SetSystem(web.System{Version: version, LogDir: logDir, Footswitch: pedals.Status})
	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		// Ends open SSE streams on shutdown instead of waiting for them.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		httpSrv.Shutdown(shutdown)
	}()

	log.Info("listening", "addr", addr, "data", dataDir, "version", version)
	if err := httpSrv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

const fontStep = 0.1

func validAction(a string) bool {
	return a == "font_up" || a == "font_down" || navigator.Action(a).Valid()
}

func runAction(ctx context.Context, srv *web.Server, action string) error {
	switch action {
	case "font_up":
		return srv.AdjustFont(ctx, fontStep)
	case "font_down":
		return srv.AdjustFont(ctx, -fontStep)
	}
	return srv.Navigate(ctx, navigator.Action(action))
}
