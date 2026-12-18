package watcher

import (
	"context"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"imeji/internal/config"
	"imeji/internal/media"
	"imeji/internal/scanner"
)

type pendingEvent struct {
	action    string // "upsert" or "delete"
	timestamp time.Time
}

// Watcher monitors the gallery directory via recursive fsnotify or polling fallback
// and dispatches debounced upsert/delete events to the scanner.
type Watcher struct {
	cfg      *config.Config
	scanner  *scanner.Scanner
	debounce time.Duration
	mu       sync.Mutex
	pending  map[string]pendingEvent
	fsw      *fsnotify.Watcher
	wg       sync.WaitGroup
}

func New(cfg *config.Config, sc *scanner.Scanner) *Watcher {
	return &Watcher{
		cfg:      cfg,
		scanner:  sc,
		debounce: 2 * time.Second,
		pending:  make(map[string]pendingEvent),
	}
}

// Start launches the debounced worker and either the native fsnotify watcher or polling watcher.
func (w *Watcher) Start(ctx context.Context) error {
	w.wg.Add(1)
	go w.debounceLoop(ctx)

	if w.cfg.WatchdogPolling {
		slog.Info("starting polling file watcher", "path", w.cfg.GalleryPath, "interval", w.cfg.WatchdogPollInterval)
		w.wg.Add(1)
		go w.pollLoop(ctx)
		return nil
	}

	slog.Info("starting native fsnotify file watcher", "path", w.cfg.GalleryPath)
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	w.fsw = fsw

	if err := w.addDirRecursive(w.cfg.GalleryPath, false); err != nil {
		_ = fsw.Close()
		return err
	}

	w.wg.Add(1)
	go w.fsnotifyLoop(ctx)
	return nil
}

// Wait blocks until all watcher goroutines shut down cleanly.
func (w *Watcher) Wait() {
	if w.fsw != nil {
		_ = w.fsw.Close()
	}
	w.wg.Wait()
}

func (w *Watcher) enqueue(path, action string) {
	if strings.Contains(path, w.cfg.RecycleBinPath) {
		return
	}
	if _, ok := media.ClassifyExtension(path); !ok {
		return
	}
	w.mu.Lock()
	w.pending[path] = pendingEvent{
		action:    action,
		timestamp: time.Now(),
	}
	w.mu.Unlock()
}

func (w *Watcher) debounceLoop(ctx context.Context) {
	defer w.wg.Done()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			type readyItem struct {
				path   string
				action string
			}
			var ready []readyItem
			now := time.Now()
			w.mu.Lock()
			for p, ev := range w.pending {
				if now.Sub(ev.timestamp) >= w.debounce {
					ready = append(ready, readyItem{path: p, action: ev.action})
					delete(w.pending, p)
				}
			}
			w.mu.Unlock()

			for _, item := range ready {
				switch item.action {
				case "upsert":
					if err := w.scanner.ProcessSingleFile(ctx, item.path); err != nil {
						slog.Error("debounced upsert failed", "path", item.path, "err", err)
					}
				case "delete":
					if err := w.scanner.DeleteSingleFile(item.path); err != nil {
						slog.Error("debounced delete failed", "path", item.path, "err", err)
					}
				}
			}
		}
	}
}

func (w *Watcher) addDirRecursive(root string, enqueueExistingFiles bool) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			slog.Warn("watcher walk error", "path", p, "err", err)
			return nil
		}
		if d.IsDir() {
			if strings.Contains(p, w.cfg.RecycleBinPath) {
				return filepath.SkipDir
			}
			if addErr := w.fsw.Add(p); addErr != nil {
				slog.Warn("failed to watch directory", "path", p, "err", addErr)
			}
			return nil
		}
		if enqueueExistingFiles {
			w.enqueue(p, "upsert")
		}
		return nil
	})
}

func (w *Watcher) fsnotifyLoop(ctx context.Context) {
	defer w.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-w.fsw.Events:
			if !ok {
				return
			}
			if event.Op.Has(fsnotify.Create) {
				if info, err := os.Stat(event.Name); err == nil && info.IsDir() {
					_ = w.addDirRecursive(event.Name, true)
					continue
				}
				w.enqueue(event.Name, "upsert")
			} else if event.Op.Has(fsnotify.Write) {
				w.enqueue(event.Name, "upsert")
			} else if event.Op.Has(fsnotify.Remove) || event.Op.Has(fsnotify.Rename) {
				w.enqueue(event.Name, "delete")
			}
		case err, ok := <-w.fsw.Errors:
			if !ok {
				return
			}
			slog.Error("fsnotify error", "err", err)
		}
	}
}

type fileSig struct {
	size  int64
	mtime int64
}

func (w *Watcher) pollLoop(ctx context.Context) {
	defer w.wg.Done()
	prev := w.snapshotDir()

	ticker := time.NewTicker(w.cfg.WatchdogPollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			curr := w.snapshotDir()
			for p, sig := range curr {
				if old, ok := prev[p]; !ok || old != sig {
					w.enqueue(p, "upsert")
				}
			}
			for p := range prev {
				if _, ok := curr[p]; !ok {
					w.enqueue(p, "delete")
				}
			}
			prev = curr
		}
	}
}

func (w *Watcher) snapshotDir() map[string]fileSig {
	snap := make(map[string]fileSig)
	_ = filepath.WalkDir(w.cfg.GalleryPath, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if strings.Contains(p, w.cfg.RecycleBinPath) {
				return filepath.SkipDir
			}
			return nil
		}
		if _, ok := media.ClassifyExtension(p); !ok {
			return nil
		}
		if info, err := d.Info(); err == nil && info.Mode().IsRegular() {
			snap[p] = fileSig{size: info.Size(), mtime: info.ModTime().Unix()}
		}
		return nil
	})
	return snap
}
