package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"imeji/internal/api"
	"imeji/internal/config"
	"imeji/internal/db"
	"imeji/internal/logging"
	"imeji/internal/scanner"
	"imeji/internal/thumbnails"
	"imeji/internal/watcher"
)

func main() {
	scanOnce := flag.Bool("scan-once", false, "Run a single initial scan and exit without starting the HTTP server")
	noScanner := flag.Bool("no-scanner", false, "Run only the HTTP API without background scanning or watching")
	flag.Parse()

	cfg := config.Load()
	if err := cfg.EnsureDirs(); err != nil {
		slog.Error("failed to initialize directories", "err", err)
		os.Exit(1)
	}

	_, logCloser := logging.Setup(cfg.LogDir, "imeji.log")
	defer logCloser.Close()

	database, err := db.Open(cfg.DBPath, 16)
	if err != nil {
		slog.Error("failed to open database", "err", err)
		os.Exit(1)
	}
	defer database.Close()

	if err := db.InitSchema(database); err != nil {
		slog.Error("failed to initialize database schema", "err", err)
		os.Exit(1)
	}

	thumbGen, err := thumbnails.NewGenerator(cfg.ThumbDir, cfg.ThumbWorkers)
	if err != nil {
		slog.Error("failed to initialize thumbnail generator", "err", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	sc := scanner.New(ctx, cfg, database, thumbGen)

	// Optional one-shot CLI mode
	if *scanOnce {
		slog.Info("running one-shot library scan", "limit", cfg.InitialScanMaxMedia)
		if err := sc.Scan(ctx, cfg.InitialScanMaxMedia); err != nil {
			slog.Error("one-shot scan failed", "err", err)
			os.Exit(1)
		}
		if err := os.WriteFile(cfg.InitialScanFlagPath, []byte("done"), 0o644); err != nil {
			slog.Error("failed to write initial scan flag", "err", err)
			os.Exit(1)
		}
		slog.Info("one-shot scan completed")
		return
	}

	// Start background scanner, real-time watcher, and thumbnail precomputation
	var bgWG sync.WaitGroup
	runScanner := cfg.EnableScanner && !*noScanner
	if runScanner {
		bgWG.Add(1)
		go func() {
			defer bgWG.Done()
			runBackgroundServices(ctx, cfg, sc)
		}()
	} else {
		slog.Info("background scanner disabled")
	}

	// Start HTTP API server immediately so /healthz and endpoints respond during scans
	apiSrv := api.NewServer(cfg, database, thumbGen, sc)
	httpSrv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           apiSrv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      300 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		slog.Info("imeji server listening", "addr", httpSrv.Addr, "background_scanner", runScanner, "scan_workers", cfg.ScanWorkers, "thumb_workers", cfg.ThumbWorkers)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("HTTP server failed", "err", err)
			stop()
		}
	}()

	<-ctx.Done()
	slog.Info("shutting down imeji gracefully...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		slog.Error("HTTP server shutdown error", "err", err)
	}

	bgWG.Wait()
	slog.Info("imeji stopped")
}

func runBackgroundServices(ctx context.Context, cfg *config.Config, sc *scanner.Scanner) {
	slog.Info("background scanner starting")

	// 1. Initial scan (only if flag file does not yet exist)
	if _, err := os.Stat(cfg.InitialScanFlagPath); os.IsNotExist(err) {
		slog.Info("running initial scan", "limit", cfg.InitialScanMaxMedia)
		if err := sc.Scan(ctx, cfg.InitialScanMaxMedia); err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Error("initial scan failed", "err", err)
		} else if err := os.WriteFile(cfg.InitialScanFlagPath, []byte("done"), 0o644); err != nil {
			slog.Error("failed to write initial scan flag", "err", err)
		} else {
			slog.Info("initial scan completed")
		}
	} else {
		slog.Info("initial scan already completed (flag exists)")
	}

	if ctx.Err() != nil {
		return
	}

	// 2. Start real-time file watcher
	w := watcher.New(cfg, sc)
	if err := w.Start(ctx); err != nil {
		slog.Error("failed to start file watcher", "err", err)
	}
	defer w.Wait()

	// 3. Adaptive background thumbnail precomputation + periodic full safety scan
	slog.Info("starting periodic safety scan & thumbnail precomputation loop", "scan_interval", cfg.ScanInterval)
	var lastThumbID int64

	for ctx.Err() == nil {
		windowStart := time.Now()
		consecutiveBatches := 0

		for ctx.Err() == nil && time.Since(windowStart) < cfg.ScanInterval {
			batchSize := 50
			if consecutiveBatches < 3 {
				batchSize = 200
			}

			processedAny, nextID, err := sc.PrecomputeMissingThumbnails(ctx, batchSize, lastThumbID)
			if err != nil {
				slog.Error("thumbnail precomputation error", "err", err)
				consecutiveBatches = 0
				sleepCtx(ctx, 10*time.Second)
				continue
			}
			lastThumbID = nextID

			if processedAny {
				consecutiveBatches++
				sleepCtx(ctx, 1*time.Second)
				continue
			}

			// Caught up for this cycle; wait out remaining interval before full safety scan
			if lastThumbID == 0 && consecutiveBatches == 0 {
				slog.Info("thumbnail precomputation caught up")
				remaining := cfg.ScanInterval - time.Since(windowStart)
				if remaining > 0 {
					sleepCtx(ctx, remaining)
				}
				break
			}

			consecutiveBatches = 0
			remaining := cfg.ScanInterval - time.Since(windowStart)
			if remaining > 10*time.Second {
				remaining = 10 * time.Second
			}
			if remaining > 0 {
				sleepCtx(ctx, remaining)
			}
		}

		if ctx.Err() != nil {
			break
		}

		slog.Info("starting periodic safety scan (unlimited)")
		if err := sc.Scan(ctx, 0); err != nil {
			slog.Error("periodic safety scan failed", "err", err)
		}
	}
}

func sleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
